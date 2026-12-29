//go:build !windows

package main

import (
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var scr = Rect{0, 0, 1920, 1080}

func eng(t *testing.T, f func(*Config)) *Engine {
	t.Helper()
	c := defaultConfig()
	if f != nil {
		f(&c)
	}
	e, err := newEngine(c)
	if err != nil {
		t.Fatal(err)
	}
	return e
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
	for name, f := range map[string]func(*Config){
		"off": func(c *Config) { c.Trail = false }, "none": func(c *Config) { c.Star, c.Banana, c.Duck, c.Poof = false, false, false, false }} {
		e := eng(t, f)
		sweep(e, 60)
		if len(e.parts) != 0 {
			t.Error(name)
		}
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
	e := eng(t, func(c *Config) { c.Right = false })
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
	for _, pc := range []int{50, 70, 100, 150, 200} {
		s, err := loadSprite("bonk07", pc)
		if err != nil || s.w != 104*pc/100 || len(s.pix) != s.w*s.h*4 {
			t.Fatal(pc, err, s.w)
		}
	}
}

type mem map[string]regVal

func (m mem) Get(k, n string) (regVal, bool) { v, ok := m[k+"|"+n]; return v, ok }
func (m mem) Set(k, n string, v regVal) error {
	if v.Str == "FAIL" {
		return errors.New("x")
	}
	m[k+"|"+n] = v
	return nil
}
func (m mem) Delete(k, n string) error { delete(m, k+"|"+n); return nil }

func TestCursorsRoundTrip(t *testing.T) {
	d := t.TempDir()
	m := mem{cursorKey + "|Arrow": {2, `C:\mine\a.cur`, 0}, cursorKey + "|": {1, "Mine", 0}, cursorKey + "|Scheme Source": {4, "", 2},
		cursorKey + "|CursorBaseSize": {4, "", 48}}
	before := maps.Clone(m)
	n := 0
	c := &cursorPack{m, filepath.Join(d, "cursors"), filepath.Join(d, "b.json"), func() error { n++; return nil }}
	for i := 0; i < 2; i++ { // the second Apply must not overwrite the backup
		if err := c.Apply(); err != nil || !c.Active() {
			t.Fatal(err)
		}
	}
	for _, r := range cursorRoles {
		if _, err := os.Stat(m[cursorKey+"|"+r.reg].Str); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.Restore(); err != nil || c.Active() || !maps.Equal(m, before) || n != 3 {
		t.Fatalf("%v %v", err, m)
	}
}

func TestCursorsAfterOldInstaller(t *testing.T) {
	d := t.TempDir()
	m := mem{cursorKey + "|Arrow": {2, `C:\Windows\Cursors\Goofy Googly\normal.ani`, 0}}
	c := &cursorPack{m, filepath.Join(d, "cursors"), filepath.Join(d, "b.json"), func() error { return nil }}
	if err := errors.Join(c.Apply(), c.Restore()); err != nil || !strings.HasSuffix(m[cursorKey+"|Arrow"].Str, "aero_arrow.cur") {
		t.Fatal(err, m)
	}
}

func TestConfigFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x", "c.json")
	if c, n := loadConfig(p); c != defaultConfig() || n != "" {
		t.Fatal("first run")
	}
	c := defaultConfig()
	c.Duck = false
	if err := saveConfig(p, c); err != nil {
		t.Fatal(err)
	}
	if g, _ := loadConfig(p); g != c {
		t.Fatal(g)
	}
	_ = os.WriteFile(p, []byte(`{"trailSize":9999,"spacing":0}`), 0o600)
	if g, _ := loadConfig(p); g.TrailSize != 200 || g.Spacing != 6 || !g.Enabled {
		t.Fatal(g)
	}
	_ = os.WriteFile(p, []byte(`{"trail`), 0o600)
	if g, n := loadConfig(p); g != defaultConfig() || n == "" {
		t.Fatal("damaged")
	}
}

func TestServerLocked(t *testing.T) {
	a := newApp(&fake{}, filepath.Join(t.TempDir(), "c.json"))
	a.host = "127.0.0.1:5"
	do := func(method, path, host, tok, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Host = host
		r.Header.Set("X-Token", tok)
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, r)
		return w
	}
	for _, x := range []struct {
		m, p, h, tok, b string
		code            int
	}{
		{"GET", "/", a.host, "", "", 200}, {"GET", "/", "evil.com", a.token, "", 403},
		{"GET", "/api/state", a.host, "", "", 403}, {"GET", "/api/state", a.host, a.token, "", 200},
		{"POST", "/api/autostart", a.host, "bad", `{"on":true}`, 403}, {"POST", "/api/autostart", a.host, a.token, `{}`, 400},
		{"POST", "/api/config", a.host, a.token, `{"duck":false,"clickSize":900}`, 200}, {"POST", "/api/config", a.host, a.token, `nope`, 400},
		{"GET", "/fx/bonk01.png", a.host, "", "", 200}, {"GET", "/fx/../ui.html", a.host, "", "", 307},
	} {
		if w := do(x.m, x.p, x.h, x.tok, x.b); w.Code != x.code {
			t.Errorf("%s %s: %d", x.m, x.p, w.Code)
		}
	}
	if c := a.config(); c.Duck || !c.Star || c.ClickSize != 200 {
		t.Error("partial update", c)
	}
	var s map[string]any
	if json.Unmarshal(do("GET", "/api/state", a.host, a.token, "").Body.Bytes(), &s) != nil || s["autostart"] != false {
		t.Error(s)
	}
	_ = http.StatusOK
}

// Writes a picture of real engine output for a human to look at.
func TestPicture(t *testing.T) {
	out := os.Getenv("FX_PICTURE")
	if out == "" {
		t.Skip()
	}
	e := eng(t, func(c *Config) { c.Sleep = true; c.SleepAfter = 2 })
	now := sweep(e, 60)
	e.Click("left", 200, 120, now-190)
	e.Click("right", 420, 120, now-190)
	e.Click("middle", 620, 120, now-210)
	img := image.NewRGBA(image.Rect(0, 0, 800, 520))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.RGBA{70, 90, 120, 255}), image.Point{}, draw.Src)
	draw.Draw(img, image.Rect(400, 0, 800, 520), image.NewUniform(color.RGBA{240, 240, 240, 255}), image.Point{}, draw.Src)
	put := func(now int64) {
		b := e.Bounds(now)
		buf := make([]byte, b.W()*b.H()*4)
		e.Render(now, buf, b.W()*4, b)
		for i := 0; i < len(buf); i += 4 {
			buf[i], buf[i+2] = buf[i+2], buf[i]
		}
		draw.Draw(img, image.Rect(b.X0, b.Y0, b.X1, b.Y1), &image.RGBA{Pix: buf, Stride: b.W() * 4, Rect: image.Rect(0, 0, b.W(), b.H())}, image.Point{}, draw.Over)
	}
	put(now)
	for i := int64(1); i < 200; i++ {
		e.Tick(in(now+i*30, 360, 430))
	}
	put(now + 6000)
	f, _ := os.Create(out)
	_ = png.Encode(f, img)
	f.Close()
}

func BenchmarkFrame(b *testing.B) {
	e, _ := newEngine(defaultConfig())
	now := sweep(e, 60)
	bd := e.Bounds(now)
	buf := make([]byte, bd.W()*bd.H()*4)
	for i := 0; i < b.N; i++ {
		e.Render(now, buf, bd.W()*4, bd)
	}
}
