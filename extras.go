package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---------- Keyboard shortcut ----------

const (
	modAlt   = 1
	modCtrl  = 2
	modShift = 4
	modWin   = 8
)

// parseHotkey turns "Ctrl+Alt+M" into what RegisterHotKey needs, plus the
// tidy spelling. A hotkey is taken away from every other program, so it needs
// two modifiers: Ctrl+C, F5 and the like can never be captured.
func parseHotkey(s string) (mods, vk int, name string, err error) {
	bad := errors.New("حتى ما ياثر على برامجك، استخدم زرين ويا حرف أو رقم، مثل Ctrl+Alt+M")
	key := ""
	for _, p := range strings.Split(strings.ToUpper(s), "+") {
		switch p = strings.TrimSpace(p); {
		case p == "CTRL":
			mods |= modCtrl
		case p == "ALT":
			mods |= modAlt
		case p == "SHIFT":
			mods |= modShift
		case p == "WIN":
			mods |= modWin
		case key != "":
			return 0, 0, "", bad
		case len(p) == 1 && (p[0] >= 'A' && p[0] <= 'Z' || p[0] >= '0' && p[0] <= '9'):
			key, vk = p, int(p[0])
		case len(p) > 1 && p[0] == 'F':
			n, e := strconv.Atoi(p[1:])
			if e != nil || n < 1 || n > 11 { // Windows keeps F12 for debuggers
				return 0, 0, "", bad
			}
			key, vk = fmt.Sprintf("F%d", n), 0x6F+n
		default:
			return 0, 0, "", bad
		}
	}
	if key == "" || mods&(mods-1) == 0 {
		return 0, 0, "", bad
	}
	for _, m := range []struct {
		bit int
		n   string
	}{{modCtrl, "Ctrl+"}, {modAlt, "Alt+"}, {modShift, "Shift+"}, {modWin, "Win+"}} {
		if mods&m.bit != 0 {
			name += m.n
		}
	}
	return mods, vk, name + key, nil
}

// ---------- One settings window ----------

// pages keeps a line open to the settings page: it tells whether one is
// showing, and lets a newer page close the older one.
type pages struct {
	mu  sync.Mutex
	cur chan string
}

func (p *pages) join() chan string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cur != nil {
		p.end("close") // the buffer always has room: "close" is sent once
	}
	p.cur = make(chan string, 8)
	return p.cur
}

// end sends a last message and forgets the page; p.mu must be held.
func (p *pages) end(msg string) {
	p.cur <- msg
	p.cur = nil
}

// quit tells the open page that the program is closing for good.
func (p *pages) quit() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cur != nil {
		p.end("quit")
	}
}
func (p *pages) leave(c chan string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cur == c {
		p.cur = nil
	}
}
func (p *pages) open() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cur != nil
}
func (p *pages) refresh() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cur != nil && len(p.cur) < cap(p.cur)-1 { // leave room for "close"
		p.cur <- "state"
	}
}

func (p *pages) serve(w http.ResponseWriter, r *http.Request) {
	c := p.join()
	defer p.leave(c)
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	beat := time.NewTicker(20 * time.Second)
	defer beat.Stop()
	msg := "hello"
	for {
		if _, err := io.WriteString(w, msg+"\n"); err != nil || rc.Flush() != nil || msg == "close" || msg == "quit" {
			return
		}
		select {
		case msg = <-c:
		case <-beat.C:
			msg = ""
		case <-r.Context().Done():
			return
		}
	}
}

// ---------- Update notice (off unless the person turns it on) ----------

var updateURL = "https://raw.githubusercontent.com/tara44x-code/Autohot.x/main/version.txt"
var versionRe = regexp.MustCompile(`^\d{1,4}(\.\d{1,4}){1,2}$`)

func newer(a, b string) bool {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < max(len(x), len(y)); i++ {
		n, m := 0, 0
		if i < len(x) {
			n, _ = strconv.Atoi(x[i])
		}
		if i < len(y) {
			m, _ = strconv.Atoi(y[i])
		}
		if n != m {
			return n > m
		}
	}
	return false
}

// latestVersion reads one small text file. Nothing about the person is sent.
func latestVersion() (string, error) {
	fail := errors.New("ما كدرت أفحص التحديث. تأكد من الإنترنت وجرب مرة ثانية")
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	q, err := http.NewRequestWithContext(ctx, "GET", updateURL, nil)
	if err != nil {
		return "", fail
	}
	r, err := http.DefaultClient.Do(q)
	if err != nil {
		return "", fail
	}
	defer r.Body.Close()
	b, err := io.ReadAll(io.LimitReader(r.Body, 64))
	v := strings.TrimSpace(string(b))
	if err != nil || r.StatusCode != 200 || !versionRe.MatchString(v) {
		return "", fail
	}
	return v, nil
}

// checkUpdate runs without the lock, since the network may be slow.
func (a *app) checkUpdate() error {
	v, err := latestVersion()
	if err != nil {
		return err
	}
	a.mu.Lock()
	fresh := newer(v, version) && a.latest != v
	a.latest = v
	a.mu.Unlock()
	if fresh {
		a.p.Notify("نسخة جديدة من Autohot.x", "الإصدار "+v+" متوفر. افتح الإعدادات حتى تنزله.")
		a.pages.refresh()
	}
	return nil
}

// ---------- A different pack every day ----------

func nextPack(list []*Pack, cur string) string {
	i := slices.IndexFunc(list, func(p *Pack) bool { return p.ID == cur })
	if i < 0 || len(list) < 2 {
		return ""
	}
	return list[(i+1)%len(list)].ID
}

func (a *app) current() string {
	if a.cfg.Effects != builtinID {
		return a.cfg.Effects
	}
	return a.cfg.Cursors
}

// daily moves to the next pack once per calendar day. If the person has
// stopped all packs, it leaves things stopped.
func (a *app) daily(now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	day := now.Format("2006-01-02")
	if !a.cfg.Daily || a.cfg.DailyDate == day {
		return
	}
	id := nextPack(a.lib.list(), a.current())
	first := a.cfg.DailyDate == ""
	if err := a.apply(func(c *Config) { c.DailyDate = day }); err != nil || first || id == "" {
		return
	}
	if err := a.use(id); err == nil {
		a.pages.refresh()
	}
}

// background runs for the life of the program.
func (a *app) background() {
	time.Sleep(20 * time.Second) // let Windows finish signing in first
	var checked time.Time
	for {
		a.daily(time.Now())
		if a.config().Updates && time.Since(checked) > 24*time.Hour {
			if a.checkUpdate() == nil {
				checked = time.Now()
			} else {
				checked = time.Now().Add(-23 * time.Hour) // offline: try again in an hour
			}
		}
		time.Sleep(time.Minute)
	}
}
