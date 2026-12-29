//go:build !windows

package main

import (
	"image"
	"image/color"
	"image/draw"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

var scr = Rect{0, 0, 1920, 1080}

func eng(t testing.TB, f func(*Config)) *Engine {
	t.Helper()
	c := defaultConfig()
	if f != nil {
		f(&c)
	}
	return newEngine(c, sampleFX(c))
}

// sampleFX stands in for an imported pack.
func sampleFX(c Config) *FX {
	mk := func(n, side, percent int, ms float64) *Anim {
		a := &Anim{ms: ms, lift: 1}
		for i := 0; i < n; i++ {
			img := image.NewNRGBA(image.Rect(0, 0, side, side))
			draw.Draw(img, image.Rect(side/4, side/4, side, side), image.NewUniform(color.NRGBA{200, uint8(i * 5), 40, uint8(255 - i*4)}), image.Point{}, draw.Src)
			a.frames = append(a.frames, spriteFrom(img).scale(side*percent/100, side*percent/100))
		}
		return a
	}
	return &FX{Trail: []*Anim{mk(12, 44, c.TrailSize, 38), mk(12, 40, c.TrailSize, 38)}, Audio: map[string][]byte{},
		Click: map[string]*Anim{"left": mk(16, 104, c.ClickSize, 32), "right": mk(16, 112, c.ClickSize, 32), "middle": mk(16, 104, c.ClickSize, 35), "sleep": mk(48, 58, c.SleepSize, 30)}}
}

func in(now int64, x, y int) Input { return Input{Now: now, X: x, Y: y, Arrow: true, Screen: scr} }
func sweep(e *Engine, n int) int64 {
	var now int64
	for i := 0; i < n; i++ {
		now = int64(i * 15)
		e.Tick(in(now, 100+i*10, 300))
	}
	return now
}

func TestTrail(t *testing.T) {
	e := eng(t, nil)
	now := sweep(e, 60)
	if len(e.parts) < 10 || len(e.parts) > maxTrail {
		t.Fatalf("particles %d", len(e.parts))
	}
	for i := int64(1); i < 60; i++ {
		e.Tick(in(now+i*15, 690, 300))
	}
	if len(e.parts) != 0 || !e.Bounds(now+900).Empty() {
		t.Fatal("trail must finish")
	}
	e = eng(t, func(c *Config) { c.Trail = false })
	sweep(e, 60)
	if len(e.parts) != 0 {
		t.Error("off")
	}
	e = eng(t, nil) // text pointer: no trail
	for i := 0; i < 50; i++ {
		x := in(int64(i*15), i*10, 5)
		x.Arrow = false
		e.Tick(x)
	}
	if len(e.parts) != 0 {
		t.Error("only arrow")
	}
}

func TestCapUnderSpam(t *testing.T) {
	e := eng(t, func(c *Config) { c.Spacing = 6; c.TrailSize = 200; c.ClickSize = 200 })
	for i := 0; i < 2000; i++ {
		x := in(int64(i*3), (i*97)%1900, (i*61)%1000)
		e.Tick(x)
		e.Click("left", x.X, x.Y, x.Now)
		if len(e.parts) > maxTrail+maxClicks {
			t.Fatal(len(e.parts))
		}
	}
}

func TestClicks(t *testing.T) {
	e := eng(t, nil)
	delete(e.fx.Click, "right")
	e.Tick(in(0, 50, 50))
	for i, b := range []string{"left", "right", "middle"} {
		e.Click(b, 50, 50, 1)
		if want := []int{1, 1, 2}[i]; len(e.parts) != want {
			t.Fatalf("%s: %d", b, len(e.parts))
		}
	}
	h := in(20, 50, 50)
	h.Hidden = true
	e.Tick(h)
	e.Click("left", 50, 50, 21)
	if len(e.parts) != 0 || !e.Bounds(21).Empty() {
		t.Fatal("nothing may show in fullscreen")
	}
}

func TestSleep(t *testing.T) {
	for _, p := range [][2]int{{500, 500}, {1919, 1079}, {0, 0}, {1919, 0}, {0, 1079}} {
		e := eng(t, func(c *Config) { c.SleepSize = 200 })
		var now int64
		for ; now < 3990; now += 30 {
			e.Tick(in(now, p[0], p[1]))
			if e.face > 0 {
				t.Fatal("too early", now)
			}
		}
		for ; now < 6000; now += 30 {
			e.Tick(in(now, p[0], p[1]))
		}
		b := e.Bounds(now)
		if e.face != 1 || b.Empty() || b.X0 < 0 || b.Y0 < 0 || b.X1 > 1920 || b.Y1 > 1080 {
			t.Fatalf("%v face %v at %+v", p, e.face, b)
		}
		for i := 0; i < 20; i++ {
			now += 15
			e.Tick(in(now, 960, 500+i%2))
		}
		if e.face != 0 {
			t.Fatal("must wake up")
		}
	}
}

func TestIdleCostsNothing(t *testing.T) {
	e := eng(t, func(c *Config) { c.Sleep = false })
	e.Tick(in(0, 1, 1))
	e.Tick(in(1000, 1, 1))
	if n := e.NextTick(1000); n != 0 {
		t.Fatal(n)
	}
	e = eng(t, nil) // must wake in time for the sleeping face
	var now int64
	e.Tick(in(0, 1, 1))
	for i := 0; i < 1000 && !e.sleeping; i++ {
		n := e.NextTick(now)
		if n <= 0 {
			t.Fatal("stalled")
		}
		now += int64(n)
		e.Tick(in(now, 1, 1))
	}
	if now < 4000 || now > 4100 {
		t.Fatal(now)
	}
}

func TestRenderStaysInBuffer(t *testing.T) {
	e := eng(t, nil)
	now := sweep(e, 60)
	e.Click("left", 690, 300, now-200)
	b := e.Bounds(now)
	stride := (b.W() + 13) * 4
	buf := make([]byte, stride*b.H())
	for i := range buf {
		buf[i] = 0xEE
	}
	e.Render(now, buf, stride, b)
	for y := 0; y < b.H(); y++ {
		for x := b.W() * 4; x < stride; x++ {
			if buf[y*stride+x] != 0xEE {
				t.Fatal("wrote outside")
			}
		}
		for x := 0; x < b.W(); x++ {
			p := buf[y*stride+x*4:]
			if p[0] > p[3] || p[1] > p[3] || p[2] > p[3] {
				t.Fatalf("not premultiplied %v", p[:4])
			}
		}
	}
}

func TestScale(t *testing.T) {
	src := sampleFX(defaultConfig()).Click["left"].frames[0]
	for _, pc := range []int{50, 70, 100, 150, 200} {
		s := src.scale(104*pc/100, 104*pc/100)
		if m := s.pix[(s.h*3/4*s.w+s.w*3/4)*4:]; len(s.pix) != s.w*s.h*4 || m[3] != 255 || m[2] != 200 || s.pix[3] != 0 {
			t.Fatal(pc, m[:4])
		}
	}
}

func TestMine(t *testing.T) {
	l := library{filepath.Join(t.TempDir(), "packs")}
	head := "RIFF\x00\x00\x00\x00WAVEfmt \x10\x00\x00\x00\x01\x00\x02\x00\x44\xac\x00\x00\x10\xb1\x02\x00\x04\x00\x10\x00data\x08\x00\x00\x00"
	wav := []byte(head + "\x00\x40\x00\x40\x00\x40\x00\x40")
	if _, err := l.addMine("x", []byte("no")); err == nil {
		t.Fatal("junk accepted")
	}
	a, err := l.addMine("رنة", wav)
	b, err2 := l.addMine("  ", wav)
	if err != nil || err2 != nil || a.ID != "u1" || b.ID != "u2" || b.Name != "صوت" {
		t.Fatal(a, b, err, err2)
	}
	for _, id := range []string{builtinID, imp(t, l, "loose.zip")[0].ID} { // own sounds work with and without a pack
		p, _ := l.get(id)
		p.Audio["left"] = "u1"
		if err := l.save(p); err != nil {
			t.Fatal(err)
		}
		c := defaultConfig()
		c.Effects = id
		if fx, err := l.load(c); err != nil || len(fx.Audio["left"]) != 8 {
			t.Fatal(id, err)
		}
	}
	if err := l.removeMine("u1"); err != nil {
		t.Fatal(err)
	}
	if p, _ := l.get(builtinID); p.Audio["left"] != "" || len(l.mine()) != 1 {
		t.Fatal("deleted sound still used")
	}
	if l.removeMine("../x") == nil {
		t.Fatal("bad id")
	}
}

type mem map[string]regVal

func (m mem) Get(k, n string) (regVal, bool) { v, ok := m[k+"|"+n]; return v, ok }
func (m mem) Set(k, n string, v regVal) error {
	m[k+"|"+n] = v
	return nil
}
func (m mem) Delete(k, n string) error { delete(m, k+"|"+n); return nil }

func TestConfigFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x", "c.json")
	if c, n := loadConfig(p); !reflect.DeepEqual(c, defaultConfig()) || n != "" {
		t.Fatal("first run")
	}
	c := defaultConfig()
	c.Follow = false
	if err := writeJSON(p, c); err != nil {
		t.Fatal(err)
	}
	if g, _ := loadConfig(p); !reflect.DeepEqual(g, c) {
		t.Fatal(g)
	}
	_ = os.WriteFile(p, []byte(`{"trailSize":9999,"spacing":0}`), 0o600)
	if g, _ := loadConfig(p); g.TrailSize != 200 || g.Spacing != 6 || !g.Enabled {
		t.Fatal(g)
	}
	_ = os.WriteFile(p, []byte(`{"trail`), 0o600)
	if g, n := loadConfig(p); !reflect.DeepEqual(g, defaultConfig()) || n == "" {
		t.Fatal("damaged")
	}
}

func imp(t *testing.T, l library, f string) []*Pack {
	t.Helper()
	b, err := os.ReadFile("/tmp/zips/" + f)
	if err != nil {
		t.Skip("sample zips not present")
	}
	ps, err := l.importZip(b, strings.TrimSuffix(f, ".zip"))
	if err != nil {
		t.Fatal(f, err)
	}
	for _, p := range ps {
		q, err := l.get(p.ID)
		if err != nil {
			t.Fatal(err)
		}
		c := defaultConfig()
		c.Effects = q.ID
		if _, err := l.load(c); err != nil {
			t.Fatal(err)
		}
	}
	return ps
}
func (p *Pack) names(ids ...string) string {
	var o []string
	for _, id := range ids {
		if s := p.seq(id); s != nil {
			o = append(o, s.Name)
		} else if s := p.sound(id); s != nil {
			o = append(o, s.Name)
		} else {
			o = append(o, "-")
		}
	}
	return strings.Join(o, ",")
}

func TestImport(t *testing.T) {
	l := library{t.TempDir()}
	p := imp(t, l, "script.zip")[0]
	if len(p.Cursors) != 17 || len(p.Shots) != 17 || len(p.Seqs) != 8 || len(p.Notes) != 0 {
		t.Errorf("%d %d %d %v", len(p.Cursors), len(p.Shots), len(p.Seqs), p.Notes)
	}
	if g := p.names(p.Click["left"], p.Click["right"], p.Click["middle"], p.Click["sleep"]); g != "bonk,honk,tada,sleep" {
		t.Error(g)
	}
	if g := p.names(p.Audio["left"], p.Audio["right"], p.Audio["middle"], p.Audio["sleep"]); g != "bonk,beep,-,snore" {
		t.Error(g)
	}
	if g := p.names(p.Trail...); g != "trailstar,trailbanana,trailduck,trailpoof" || len(p.Follow) != 0 {
		t.Error(g, p.Follow)
	}
	if p.seq(p.Click["middle"]).Ms != 35 {
		t.Error("speed")
	}

	for _, f := range []string{"loose.zip", "nested.zip"} {
		p = imp(t, l, f)[0]
		var have []string
		for _, r := range cursorRoles {
			if p.Cursors[r.reg] != "" {
				have = append(have, r.reg)
			}
		}
		if g := strings.Join(have, " "); g != "Arrow Help Wait IBeam SizeNWSE Hand" {
			t.Error(g)
		}
		if g := p.names(p.Click["left"], p.Click["right"]) + "|" + p.names(p.Trail...); g != "explosion,splash|trail" {
			t.Error(g)
		}
		if g := p.names(p.Audio["left"], p.Audio["right"], p.Audio["middle"]); g != "click,right,click" {
			t.Error(g)
		}
		if len(p.Notes) != 2 {
			t.Error(p.Notes)
		}
		if q := p.seq(p.Click["left"]); q.N != 6 || q.Ms != 60 {
			t.Error(q)
		}
	}
	ps := imp(t, l, "two.zip")
	if len(ps) != 2 || ps[0].Name != "two - Blue" || len(ps[1].Sounds) != 1 {
		t.Error(len(ps))
	}
	es, _ := os.ReadDir(filepath.Dir(l.dir))
	if len(es) != 1 {
		t.Error("something was written outside the library", es)
	}
	for _, f := range []string{"empty.zip", "bomb.zip"} {
		b, _ := os.ReadFile("/tmp/zips/" + f)
		if _, err := l.importZip(b, "x"); err == nil {
			t.Error(f, "must be refused")
		}
	}
	if _, err := l.importZip([]byte("Rar!"), "x"); err == nil {
		t.Error("rar")
	}
	es, _ = os.ReadDir(l.dir)
	for _, e := range es {
		if strings.HasPrefix(e.Name(), "tmp-") {
			t.Error("left over", e.Name())
		}
	}
}

// Uses the real pack whose 2.1 MB pointers Windows refused.
func TestSlim(t *testing.T) {
	b, err := os.ReadFile("/mnt/user-data/uploads/afe5166c-Realm_of_Legends_Cursors.zip")
	if err != nil {
		t.Skip()
	}
	l := library{t.TempDir()}
	ps, err := l.importZip(b, "Realm")
	if err != nil {
		t.Fatal(err)
	}
	p := ps[0]
	files, still, failed := prepareCursors(l.path(p.ID), p, os.ReadFile, writeFileAtomic, func(f string) bool {
		return !strings.HasSuffix(f, "help.ani") // pretend this one still fails
	}, filepath.Join)
	if len(files) != 17 || len(still) != 1 || len(failed) != 0 || !strings.HasSuffix(files["Help"], "Help-still.cur") {
		t.Fatal(len(files), still, failed)
	}
	for role, f := range files {
		x, _ := os.ReadFile(f)
		orig, _ := os.ReadFile(l.path(p.ID, "cur", p.Cursors[role]))
		if len(x) > cursorBudget || !isCursor(zfile{ext: filepath.Ext(f), data: x}) {
			t.Error(role, len(x))
		}
		if _, err := cursorImage(x); err != nil {
			t.Error(role, err)
		}
		n, _ := aniFrames(x)
		m, _ := aniFrames(orig)
		if strings.HasSuffix(f, ".ani") && len(n) != len(m) {
			t.Error(role, "lost frames")
		}
		if strings.HasSuffix(f, ".cur") && role != "Help" && string(x) != string(orig) {
			t.Error(role, "small files must stay untouched")
		}
	}
	if out := os.Getenv("SLIM_OUT"); out != "" {
		x, _ := os.ReadFile(files["Arrow"])
		_ = os.WriteFile(out, x, 0o600)
	}
}

// The sample is a real pack, present only on the build machine.
func TestRealmPack(t *testing.T) {
	b, err := os.ReadFile("/mnt/user-data/uploads/afe5166c-Realm_of_Legends_Cursors.zip")
	if err != nil {
		t.Skip()
	}
	l := library{t.TempDir()}
	ps, err := l.importZip(b, "Realm")
	if err != nil || len(ps) != 1 {
		t.Fatal(err)
	}
	p := ps[0]
	if s := p.seq(p.Click["sleep"]); s.Name != "idle" || s.Ms != 90 || s.Size != 80 {
		t.Error(s)
	}
	if g := p.names(p.Audio["left"], p.Audio["right"], p.Audio["middle"]); g != "left_click,right_click,middle_click" || len(p.Cursors) != 17 {
		t.Error(g)
	}
	c := defaultConfig()
	c.Effects = p.ID
	fx, err := l.load(c)
	if err != nil {
		t.Fatal(err)
	}
	if fx.Trail[0].lift != 0 || fx.Trail[1].lift != -1 || fx.Trail[2].lift != 1 || fx.Trail[3].lift != 0 {
		t.Error("sparkle floats, ember rises, leaf falls, rune floats")
	}
}

func FuzzCursor(f *testing.F) {
	for _, n := range []string{"small.cur"} {
		if b, err := os.ReadFile("/tmp/cur/" + n); err == nil {
			f.Add(b)
		}
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		_, _ = cursorImage(b)
		parseINF(string(b))
		_, _ = wavSamples(b)
		trimCUR(b, 32)
		trimANI(b, 32)
		stillCursor(b)
	})
}

func TestCursorsApplyRestore(t *testing.T) {
	l := library{t.TempDir()}
	p := imp(t, l, "loose.zip")[0]
	m := mem{cursorKey + "|CursorBaseSize": {4, "", 48}, cursorKey + "|Arrow": {2, `C:\mine\a.cur`, 0}}
	c := cursorSetter{m, func() error { return nil }}
	files, still, failed := prepareCursors(l.path(p.ID), p, os.ReadFile, writeFileAtomic, func(string) bool { return true }, filepath.Join)
	if err := c.Apply(files); err != nil || len(still)+len(failed) != 0 {
		t.Fatal(err, still, failed)
	}
	if v := m[cursorKey+"|Arrow"].Str; v != l.path(p.ID, "live", "arrow.ani") {
		t.Error(v)
	}
	if v := m[cursorKey+"|SizeAll"].Str; v != `%SystemRoot%\cursors\aero_move.cur` {
		t.Error("missing role must be Windows' own", v)
	}
	if err := c.Restore(); err != nil || m[cursorKey+"|"].Str != "Windows Default" || !strings.HasSuffix(m[cursorKey+"|Arrow"].Str, "aero_arrow.cur") ||
		m[cursorKey+"|CursorBaseSize"].Num != 48 {
		t.Error(err, m)
	}
	if _, ok := m[schemesKey+"|"+schemeName]; ok {
		t.Error("scheme left")
	}
	for _, r := range cursorRoles {
		if strings.Contains(m[cursorKey+"|"+r.reg].Str, l.dir) {
			t.Error(r.reg)
		}
	}
}

func TestDamagedPackFallsBack(t *testing.T) {
	d := t.TempDir()
	a := newApp(&fake{}, d)
	p := imp(t, a.lib, "loose.zip")[0]
	if err := a.update(func(c *Config) { c.Effects = p.ID }); err != nil || a.cfg.Effects != p.ID {
		t.Fatal(err)
	}
	_ = os.RemoveAll(a.lib.path(p.ID, "fx"))
	a.fx = nil // as after a restart
	if err := a.update(func(*Config) {}); err != nil || a.cfg.Effects != builtinID || a.notice == "" {
		t.Fatal(err, a.cfg.Effects)
	}
}

func TestFollowAndStill(t *testing.T) {
	e := eng(t, nil)
	e.fx.Follow = e.fx.Trail[:2]
	e.fx.Click["left"] = &Anim{frames: e.fx.Trail[0].frames[:1], ms: 32}
	now := sweep(e, 60)
	if e.word != 1 {
		t.Error("word", e.word)
	}
	e.Click("left", 500, 500, now)
	if e.Bounds(now+400).Y1 < 500 || len(e.parts) == 0 {
		t.Error("a single picture must stay visible")
	}
	for i := int64(1); i < 200; i++ {
		e.Tick(in(now+i*15, 690, 300))
	}
	if e.word != 0 || len(e.parts) != 0 {
		t.Error("must hide")
	}
}

func TestServerLocked(t *testing.T) {
	a := newApp(&fake{}, t.TempDir())
	a.host = "127.0.0.1:5"
	h := a.handler()
	do := func(method, path, host, tok, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host = host
		r.Header.Set("X-Token", tok)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for _, x := range []struct {
		m, p, h, tok, b string
		code            int
	}{
		{"GET", "/", a.host, "", "", 200}, {"GET", "/", "evil.com", a.token, "", 403},
		{"GET", "/api/state", a.host, "", "", 403}, {"GET", "/api/state", a.host, a.token, "", 200},
		{"POST", "/api/import", a.host, "bad", "x", 403}, {"POST", "/api/import", a.host, a.token, "x", 400},
		{"POST", "/api/autostart", a.host, a.token, `{}`, 400}, {"POST", "/api/config", a.host, a.token, `nope`, 400},
		{"POST", "/api/config", a.host, a.token, `{"follow":false,"clickSize":900,"effects":"../x"}`, 200},
		{"POST", "/api/use", a.host, a.token, `{"id":"../../x"}`, 400}, {"POST", "/api/delete", a.host, a.token, `{"id":"builtin"}`, 400},
		{"POST", "/api/delete", a.host, a.token, `{"id":".."}`, 400},
		{"GET", "/pack/builtin/fx/bonk/01.png", a.host, "", "", 404}, {"POST", "/api/pointer", a.host, a.token, `{"size":9999}`, 400}, {"POST", "/api/pointer", a.host, a.token, `{"size":70}`, 200},
		{"POST", "/api/mine", a.host, "bad", "x", 403}, {"POST", "/api/unmine", a.host, a.token, `{"sound":"../a"}`, 400},
		{"GET", "/pack/aaaaaaaaaaaa/shot/pack.json", a.host, "", "", 404}, {"GET", "/pack/..%2f..%2f/fx/a/01.png", a.host, "", "", 404},
	} {
		if w := do(x.m, x.p, x.h, x.tok, x.b); w.Code != x.code {
			t.Errorf("%s %s %s: %d", x.m, x.p, x.b, w.Code)
		}
	}
	if c := a.config(); c.Follow || !c.Trail || c.ClickSize != 200 || c.Effects != builtinID {
		t.Error("partial update", c)
	}
}

func TestHotkey(t *testing.T) {
	for in, want := range map[string]string{"alt+ctrl+m": "Ctrl+Alt+M", "Ctrl+Alt+F9": "Ctrl+Alt+F9", "win+shift+5": "Shift+Win+5", "F9": "", "Ctrl+F2": "", "Ctrl+C": "", "Win+E": "",
		"M": "", "Shift+M": "", "F": "", "F12": "", "Ctrl": "", "Ctrl+A+B": "", "Shift+F": "", "": "", "Ctrl+É": ""} {
		if _, _, n, err := parseHotkey(in); n != want || (err == nil) != (want != "") {
			t.Errorf("%q: %q %v", in, n, err)
		}
	}
	if m, vk, _, _ := parseHotkey("Ctrl+Alt+M"); m != 3 || vk != 'M' {
		t.Error(m, vk)
	}
	if _, vk, _, _ := parseHotkey("Ctrl+Alt+F1"); vk != 0x70 {
		t.Error(vk)
	}
}

func TestExeName(t *testing.T) {
	for in, want := range map[string]string{`"C:\Games\Foo.EXE"`: "foo.exe", "foo": "foo.exe", " ": "", "a|b": "", `C:\`: ""} {
		if g := exeName(in); g != want {
			t.Error(in, g)
		}
	}
}

func TestPagesQuit(t *testing.T) {
	var p pages
	p.quit() // nothing open: harmless
	old := p.join()
	cur := p.join()
	if <-old != "close" || !p.open() {
		t.Fatal("a newer page must close the older one")
	}
	p.leave(old)
	if !p.open() {
		t.Fatal("the old page leaving must not hide the new one")
	}
	p.quit()
	p.quit()
	if <-cur != "quit" || p.open() || len(cur) != 0 {
		t.Fatal("quit")
	}
}

func TestDaily(t *testing.T) {
	f := &fake{}
	a := newApp(f, t.TempDir())
	x, y := imp(t, a.lib, "loose.zip")[0], imp(t, a.lib, "script.zip")[0]
	day := time.Date(2026, 12, 29, 23, 0, 0, 0, time.UTC)
	a.mu.Lock()
	_ = a.use(x.ID)
	a.mu.Unlock()
	a.daily(day.AddDate(0, 0, 5)) // off
	if a.cfg.Effects != x.ID || a.cfg.DailyDate != "" {
		t.Fatal("changed while off")
	}
	_ = a.update(func(c *Config) { c.Daily = true })
	for i, want := range []string{x.ID, x.ID, y.ID, x.ID} { // today, again today, tomorrow, day after
		a.daily(day.AddDate(0, 0, max(0, i-1)))
		if a.cfg.Effects != want || i > 1 && f.cursors != want {
			t.Fatal(i, a.cfg.Effects, f.cursors)
		}
	}
	_ = a.update(func(c *Config) { c.Effects, c.Cursors = builtinID, "" })
	a.daily(day.AddDate(0, 0, 9))
	if a.cfg.Effects != builtinID {
		t.Fatal("must stay stopped")
	}
}

func TestUpdate(t *testing.T) {
	for _, x := range [][2]string{{"1.10", "1.9"}, {"2.0", "1.9.9"}, {"1.3.1", "1.3"}} {
		if !newer(x[0], x[1]) || newer(x[1], x[0]) || newer(x[0], x[0]) {
			t.Error(x)
		}
	}
	if b, _ := os.ReadFile("version.txt"); strings.TrimSpace(string(b)) != version {
		t.Error("version.txt must match")
	}
	body, code := "9.9\n", 200
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code); _, _ = w.Write([]byte(body)) }))
	defer s.Close()
	old := updateURL
	updateURL = s.URL
	defer func() { updateURL = old }()
	f := &fake{}
	a := newApp(f, t.TempDir())
	if a.checkUpdate() != nil || a.checkUpdate() != nil || a.latest != "9.9" || f.told != 1 {
		t.Error("notice must come once", a.latest, f.told)
	}
	for _, b := range []string{"<html>", "9.9<script>", ""} {
		if body = b; a.checkUpdate() == nil {
			t.Error(b)
		}
	}
	if body, code = "9.9", 404; a.checkUpdate() == nil {
		t.Error("404")
	}
}

func BenchmarkFrame(b *testing.B) {
	e := eng(b, nil)
	now := sweep(e, 60)
	bd := e.Bounds(now)
	buf := make([]byte, bd.W()*bd.H()*4)
	for i := 0; i < b.N; i++ {
		e.Render(now, buf, bd.W()*4, bd)
	}
}
