package main

import (
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"sync"
	"time"
)

const version = "1.0"

//go:embed ui.html
var uiHTML []byte

//go:embed assets/preview/*.png assets/icon.png
var previewFS embed.FS

// platform is everything the settings page can ask Windows to do.
type platform interface {
	Autostart() bool
	SetAutostart(on bool) error
	CursorsActive() bool
	SetCursors(on bool) error
	OldScriptRunning() bool
	ConfigChanged(c Config)
	Quit()
}

type app struct {
	p      platform
	path   string
	mu     sync.Mutex
	cfg    Config
	notice string
	token  string
	host   string
}

func newApp(p platform, path string) *app {
	a := &app{p: p, path: path}
	a.cfg, a.notice = loadConfig(path)
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	a.token = hex.EncodeToString(b)
	return a
}

func (a *app) config() Config {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg
}

func (a *app) update(f func(*Config)) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	c := a.cfg
	f(&c)
	c.normalize()
	if err := saveConfig(a.path, c); err != nil {
		return errors.New("ما كدرت أحفظ الإعدادات: " + err.Error())
	}
	a.cfg = c
	a.p.ConfigChanged(c)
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

func (a *app) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; img-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		h.Set("Cache-Control", "no-store")
		_, _ = w.Write(uiHTML)
	})
	fx, _ := fs.Sub(fxFS, "assets/fx")
	pv, _ := fs.Sub(previewFS, "assets")
	mux.Handle("GET /fx/", http.StripPrefix("/fx/", http.FileServerFS(fx)))
	mux.Handle("GET /img/", http.StripPrefix("/img/", http.FileServerFS(pv)))

	api := func(pat string, f func(r *http.Request) (any, error)) {
		mux.HandleFunc(pat, func(w http.ResponseWriter, r *http.Request) {
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Token")), []byte(a.token)) != 1 {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
			v, err := f(r)
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			if err != nil {
				w.WriteHeader(http.StatusBadRequest)
				v = map[string]string{"error": err.Error()}
			}
			_ = json.NewEncoder(w).Encode(v)
		})
	}
	state := func() any {
		a.mu.Lock()
		defer a.mu.Unlock()
		return map[string]any{"config": a.cfg, "defaults": defaultConfig(), "autostart": a.p.Autostart(),
			"cursors": a.p.CursorsActive(), "oldScript": a.p.OldScriptRunning(), "version": version, "notice": a.notice}
	}
	api("GET /api/state", func(r *http.Request) (any, error) { return state(), nil })
	api("POST /api/config", func(r *http.Request) (any, error) {
		c := a.config()
		if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
			return nil, errors.New("بيانات غير صحيحة")
		}
		if err := a.update(func(x *Config) { *x = c }); err != nil {
			return nil, err
		}
		return state(), nil
	})
	toggle := func(set func(bool) error) func(r *http.Request) (any, error) {
		return func(r *http.Request) (any, error) {
			var q struct{ On *bool }
			if err := json.NewDecoder(r.Body).Decode(&q); err != nil || q.On == nil {
				return nil, errors.New("بيانات غير صحيحة")
			}
			if err := set(*q.On); err != nil {
				return nil, err
			}
			return state(), nil
		}
	}
	api("POST /api/autostart", toggle(a.p.SetAutostart))
	api("POST /api/cursors", toggle(a.p.SetCursors))
	api("POST /api/quit", func(r *http.Request) (any, error) {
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
