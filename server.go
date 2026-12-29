package main

import (
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"time"
)

const version = "1.7"

//go:embed ui.html
var uiHTML []byte

//go:embed assets/icon.png assets/banner.gif assets/dev.jpg assets/name.ttf
var imgFS embed.FS

// platform is everything the settings page can ask Windows to do.
type platform interface {
	Autostart() bool
	SetAutostart(on bool) error
	ApplyCursors(dir string, p *Pack) error
	RestoreCursors() error
	OldScriptRunning() bool
	PointerSize() int // pixels, 32 is the Windows default
	SetPointerSize(px int) error
	SetHotkey(combo string) error // "" removes it
	Apps() []AppInfo              // programs with a window open now
	Notify(title, text string)
	Changed(c Config, fx *FX)
	Play(pcm []byte)
	Quit()
}

type AppInfo struct {
	Exe   string `json:"exe"`
	Title string `json:"title"`
}

type app struct {
	pages  pages
	latest string // newest version seen online
	p      platform
	path   string
	lib    library
	mu     sync.Mutex
	cfg    Config
	notice string
	token  string
	host   string
	fx     *FX // last loaded effects, reused until something they depend on changes
	fxKey  fxKey
	rev    int // counts pack edits
}

type fxKey struct {
	pack                       string
	trail, click, sleep, sound int
	rev                        int
}

func (a *app) key(c Config) fxKey {
	v := 0
	if c.Sound {
		v = c.Volume
	}
	return fxKey{c.Effects, c.TrailSize, c.ClickSize, c.SleepSize, v, a.rev}
}

func newApp(p platform, dir string) *app {
	a := &app{p: p, path: filepath.Join(dir, "config.json"), lib: library{filepath.Join(dir, "packs")}}
	a.cfg, a.notice = loadConfig(a.path)
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	a.token = hex.EncodeToString(b)
	return a
}

// effects loads what the config asks for; a damaged pack falls back to the
// built-in effects instead of stopping the program.
func (a *app) effects(c *Config) (*FX, error) {
	if a.fx != nil && a.fxKey == a.key(*c) {
		return a.fx, nil
	}
	fx, err := a.lib.load(*c)
	if err != nil && c.Effects != builtinID {
		c.Effects = builtinID
		a.notice = "ما انقرا بكج المؤثرات، فوكفت المؤثرات."
		fx, err = a.lib.load(*c)
	}
	if err == nil {
		a.fx, a.fxKey = fx, a.key(*c)
	}
	return fx, err
}

func (a *app) warn(s string) {
	a.mu.Lock()
	a.notice = s
	a.mu.Unlock()
}

func (a *app) config() Config {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

func (a *app) update(f func(*Config)) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.apply(f)
}

// apply needs a.mu held.
func (a *app) apply(f func(*Config)) error {
	c := a.cfg
	f(&c)
	c.normalize()
	fx, err := a.effects(&c)
	if err != nil {
		return err
	}
	if err := writeJSON(a.path, c); err != nil {
		return errors.New("ما كدرت أحفظ الإعدادات: " + err.Error())
	}
	a.cfg = c
	a.p.Changed(c, fx)
	return nil
}

func (a *app) listen(addr string) error {
	l, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	a.host = l.Addr().String()
	s := &http.Server{Handler: a.handler(), ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = s.Serve(l) }()
	return nil
}

// The token sits after '#', so browsers never put it in a request or referrer.
func (a *app) url() string { return "http://" + a.host + "/#" + a.token }

func (a *app) allowed(r *http.Request) bool {
	return subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Token")), []byte(a.token)) == 1
}

// use switches to a pack; a.mu must be held.
func (a *app) use(id string) error {
	p, err := a.lib.get(id)
	if err != nil {
		return err
	}
	a.notice = ""
	var bad error // a pointer problem must not hold back the effects
	if len(p.Cursors) > 0 {
		bad = a.p.ApplyCursors(a.lib.path(p.ID), p)
	}
	err = a.apply(func(c *Config) {
		if len(p.Cursors) > 0 && bad == nil {
			c.Cursors = p.ID
		}
		if p.hasEffects() {
			c.Effects = p.ID
		}
	})
	return errors.Join(bad, err)
}

type request struct {
	Combo string            `json:"combo"`
	ID    string            `json:"id"`
	On    *bool             `json:"on"`
	Sound string            `json:"sound"`
	Size  int               `json:"size"`
	Trail []string          `json:"trail"`
	Click map[string]string `json:"click"`
	Audio map[string]string `json:"audio"`
}

var (
	errBad   = errors.New("بيانات غير صحيحة")
	fxPath   = regexp.MustCompile(`^[a-z0-9]{1,20}/[0-9]{2,3}\.png$`)
	shotPath = regexp.MustCompile(`^[A-Za-z]{2,12}\.png$`)
	soundID  = regexp.MustCompile(`^a[0-9]{1,2}$`)
)

func (a *app) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; img-src 'self'; font-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		h.Set("Cache-Control", "no-store")
		_, _ = w.Write(uiHTML)
	})
	img, _ := fs.Sub(imgFS, "assets")
	mux.Handle("GET /img/", http.StripPrefix("/img/", http.FileServerFS(img)))
	// Pack pictures: <img> cannot send the token, so only PNGs at exact, checked paths are served.
	mux.HandleFunc("GET /pack/{id}/{kind}/{rest...}", func(w http.ResponseWriter, r *http.Request) {
		id, kind, rest := r.PathValue("id"), r.PathValue("kind"), r.PathValue("rest")
		var fsys fs.FS
		switch {
		case !idRe.MatchString(id):
		case kind == "fx" && fxPath.MatchString(rest):
			fsys = a.lib.frames(id)
		case kind == "shot" && shotPath.MatchString(rest):
			fsys = os.DirFS(a.lib.path(id, "shot"))
		}
		if fsys == nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
		http.ServeFileFS(w, r, fsys, rest)
	})

	api := func(pat string, limit int64, f func(r *http.Request) (any, error)) {
		mux.HandleFunc(pat, func(w http.ResponseWriter, r *http.Request) {
			if !a.allowed(r) {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
			v, err := f(r)
			if raw, ok := v.([]byte); ok && err == nil {
				w.Header().Set("Content-Type", "application/octet-stream")
				_, _ = w.Write(raw)
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				v = map[string]string{"error": err.Error()}
			}
			_ = json.NewEncoder(w).Encode(v)
		})
	}
	state := func() (any, error) {
		a.mu.Lock()
		defer a.mu.Unlock()
		cur, err := a.lib.get(a.cfg.Effects)
		if err != nil {
			cur = builtinPack()
		}
		update := ""
		if newer(a.latest, version) {
			update = a.latest
		}
		return map[string]any{"update": update, "current": cur, "mine": a.lib.mine(), "pointer": a.p.PointerSize(), "config": a.cfg, "defaults": defaultConfig(), "packs": a.lib.list(), "autostart": a.p.Autostart(),
			"oldScript": a.p.OldScriptRunning(), "version": version, "bits": strconv.IntSize, "notice": a.notice}, nil
	}
	const small = 64 << 10
	// post reads a JSON body, runs f while holding the lock, and answers with the new state.
	post := func(name string, f func(q *request) error) {
		api("POST /api/"+name, small, func(r *http.Request) (any, error) {
			var q request
			if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
				return nil, errBad
			}
			a.mu.Lock()
			err := f(&q)
			a.mu.Unlock()
			if err != nil {
				return nil, err
			}
			return state()
		})
	}
	api("GET /api/state", small, func(r *http.Request) (any, error) { return state() })
	api("POST /api/config", small, func(r *http.Request) (any, error) {
		a.mu.Lock()
		c := a.cfg
		a.mu.Unlock()
		keep := c
		if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
			return nil, errBad
		}
		// These change only through their own calls.
		c.Effects, c.Cursors, c.Hotkey, c.DailyDate = keep.Effects, keep.Cursors, keep.Hotkey, keep.DailyDate
		if c.Daily != keep.Daily {
			c.DailyDate = "" // start counting from today
		}
		if err := a.update(func(x *Config) { *x = c }); err != nil {
			return nil, err
		}
		return state()
	})
	post("autostart", func(q *request) error {
		if q.On == nil {
			return errBad
		}
		return a.p.SetAutostart(*q.On)
	})
	post("use", func(q *request) error { return a.use(q.ID) })
	post("hotkey", func(q *request) error {
		name := ""
		if q.Combo != "" {
			var err error
			if _, _, name, err = parseHotkey(q.Combo); err != nil {
				return err
			}
		}
		if err := a.p.SetHotkey(name); err != nil {
			_ = a.p.SetHotkey(a.cfg.Hotkey)
			return err
		}
		return a.apply(func(c *Config) { c.Hotkey = name })
	})
	api("GET /api/apps", small, func(*http.Request) (any, error) { return a.p.Apps(), nil })
	api("POST /api/update", small, func(*http.Request) (any, error) {
		if err := a.checkUpdate(); err != nil {
			return nil, err
		}
		return state()
	})
	mux.HandleFunc("GET /api/live", func(w http.ResponseWriter, r *http.Request) {
		if !a.allowed(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		a.pages.serve(w, r)
	})
	post("pointer", func(q *request) error {
		if q.Size < 32 || q.Size > 256 {
			return errBad
		}
		return a.p.SetPointerSize(q.Size &^ 15)
	})
	restore := func() error {
		if err := a.p.RestoreCursors(); err != nil {
			return err
		}
		return a.apply(func(c *Config) { c.Cursors = "" })
	}
	post("restore", func(*request) error { return restore() })
	post("stop", func(q *request) error {
		if a.cfg.Cursors != "" {
			if err := restore(); err != nil {
				return err
			}
		}
		return a.apply(func(c *Config) { c.Effects = builtinID })
	})
	post("delete", func(q *request) error {
		if _, err := a.lib.get(q.ID); err != nil {
			return err
		}
		if a.cfg.Cursors == q.ID { // never leave Windows pointing at deleted files
			if err := restore(); err != nil {
				return err
			}
		}
		if a.cfg.Effects == q.ID {
			if err := a.apply(func(c *Config) { c.Effects = builtinID }); err != nil {
				return err
			}
		}
		return a.lib.remove(q.ID)
	})
	post("edit", func(q *request) error {
		p, err := a.lib.get(q.ID)
		if err != nil {
			return err
		}
		if q.Trail != nil {
			p.Trail = q.Trail
		}
		for j, id := range q.Click {
			p.Click[j] = id
		}
		for j, id := range q.Audio {
			p.Audio[j] = id
		}
		if err := a.lib.save(p); err != nil {
			return err
		}
		a.rev++
		return a.apply(func(*Config) {})
	})
	post("play", func(q *request) error {
		p, err := a.lib.get(q.ID)
		if err != nil {
			return err
		}
		pcm, err := a.lib.samples(p, q.Sound)
		if err != nil {
			return err
		}
		a.p.Play(applyVolume(pcm, max(a.cfg.Volume, 10)))
		return nil
	})
	api("POST /api/import", maxZip, func(r *http.Request) (any, error) {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, fmt.Errorf("الملف أكبر من %d ميكابايت", maxZip>>20)
		}
		return a.lib.importZip(b, r.URL.Query().Get("name"))
	})
	soundOf := func(r *http.Request) (*Pack, *Sound, error) {
		p, err := a.lib.get(r.URL.Query().Get("pack"))
		if err != nil {
			return nil, nil, err
		}
		s := p.sound(r.URL.Query().Get("id"))
		if s == nil || !soundID.MatchString(s.ID) {
			return nil, nil, errors.New("الصوت غير موجود")
		}
		return p, s, nil
	}
	api("GET /api/sound", small, func(r *http.Request) (any, error) {
		p, s, err := soundOf(r)
		if err != nil {
			return nil, err
		}
		return os.ReadFile(a.lib.path(p.ID, "snd", s.ID+".src"))
	})
	// The page sends each sound back as plain wav, or empty if it could not read it.
	api("POST /api/sound", maxSoundBytes+100, func(r *http.Request) (any, error) {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, errBad
		}
		a.mu.Lock()
		err = func() error {
			p, s, err := soundOf(r)
			if err != nil {
				return err
			}
			if len(b) == 0 {
				s.Bad = true
			} else {
				if _, err := wavSamples(b); err != nil {
					return err
				}
				if err := writeFileAtomic(a.lib.path(p.ID, "snd", s.ID+".wav"), b); err != nil {
					return err
				}
				s.Ready, s.Bad = true, false
				_ = os.Remove(a.lib.path(p.ID, "snd", s.ID+".src"))
			}
			if err := a.lib.save(p); err != nil {
				return err
			}
			if a.cfg.Effects == p.ID {
				a.rev++
				return a.apply(func(*Config) {})
			}
			return nil
		}()
		a.mu.Unlock()
		if err != nil {
			return nil, err
		}
		return state()
	})
	api("POST /api/mine", maxSoundBytes+100, func(r *http.Request) (any, error) {
		b, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, errBad
		}
		a.mu.Lock()
		_, err = a.lib.addMine(r.URL.Query().Get("name"), b)
		a.mu.Unlock()
		if err != nil {
			return nil, err
		}
		return state()
	})
	post("unmine", func(q *request) error {
		if err := a.lib.removeMine(q.Sound); err != nil {
			return err
		}
		a.rev++
		return a.apply(func(*Config) {})
	})
	api("POST /api/quit", small, func(r *http.Request) (any, error) {
		time.AfterFunc(200*time.Millisecond, a.p.Quit)
		return map[string]bool{"ok": true}, nil
	})
	// The Host check stops web pages using DNS rebinding from reaching us.
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != a.host {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	})
}
