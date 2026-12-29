package main

import (
	"embed"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

//go:embed assets/cursors
var curFS embed.FS

const (
	cursorKey  = `Control Panel\Cursors`
	schemesKey = `Control Panel\Cursors\Schemes`
	schemeName = "Autohot.x - Goofy Googly"
	regSZ      = 1
	regExpand  = 2
	regDword   = 4
)

// Order matters: it is the order Windows uses inside a saved scheme.
var cursorRoles = []struct{ reg, file, windows string }{
	{"Arrow", "normal.ani", "aero_arrow.cur"}, {"Help", "help.ani", "aero_helpsel.cur"},
	{"AppStarting", "working.ani", "aero_working.ani"}, {"Wait", "busy.ani", "aero_busy.ani"},
	{"Crosshair", "precision.ani", ""}, {"IBeam", "text.cur", ""}, {"NWPen", "handwriting.cur", "aero_pen.cur"},
	{"No", "unavailable.ani", "aero_unavail.cur"}, {"SizeNS", "vert.cur", "aero_ns.cur"}, {"SizeWE", "horz.cur", "aero_ew.cur"},
	{"SizeNWSE", "dgn1.cur", "aero_nwse.cur"}, {"SizeNESW", "dgn2.cur", "aero_nesw.cur"}, {"SizeAll", "move.cur", "aero_move.cur"},
	{"UpArrow", "alternate.cur", "aero_up.cur"}, {"Hand", "link.ani", "aero_link.cur"},
	{"Pin", "pin.cur", "aero_pin.cur"}, {"Person", "person.cur", "aero_person.cur"},
}

type regVal struct {
	Type uint32 `json:"type"`
	Str  string `json:"str"`
	Num  uint32 `json:"num"`
}

// registry covers HKEY_CURRENT_USER only, so no admin rights are ever needed.
type registry interface {
	Get(key, name string) (regVal, bool)
	Set(key, name string, v regVal) error
	Delete(key, name string) error
}

type cursorPack struct {
	reg    registry
	dir    string // where cursor files are copied
	backup string // json with the user's previous pointers
	reload func() error
}

func (c *cursorPack) Active() bool {
	v, ok := c.reg.Get(cursorKey, "Arrow")
	return ok && strings.EqualFold(v.Str, filepath.Join(c.dir, "normal.ani"))
}

func savedNames() []string {
	n := []string{"", "Scheme Source"}
	for _, r := range cursorRoles {
		n = append(n, r.reg)
	}
	return n
}

func (c *cursorPack) Apply() error {
	for _, r := range cursorRoles {
		b, err := curFS.ReadFile("assets/cursors/" + r.file)
		if err != nil {
			return err
		}
		dst := filepath.Join(c.dir, r.file)
		if old, err := os.ReadFile(dst); err == nil && string(old) == string(b) {
			continue
		}
		if err := writeFileAtomic(dst, b); err != nil {
			return err
		}
	}
	if !c.Active() {
		saved := map[string]regVal{}
		for _, n := range savedNames() {
			if v, ok := c.reg.Get(cursorKey, n); ok {
				saved[n] = v
			}
		}
		b, _ := json.MarshalIndent(saved, "", "  ")
		if err := writeFileAtomic(c.backup, b); err != nil {
			return err // never change pointers without a way back
		}
	}
	var all []string
	for _, r := range cursorRoles {
		p := filepath.Join(c.dir, r.file)
		all = append(all, p)
		if err := c.reg.Set(cursorKey, r.reg, regVal{Type: regExpand, Str: p}); err != nil {
			return errors.Join(err, c.Restore())
		}
	}
	_ = c.reg.Set(schemesKey, schemeName, regVal{Type: regExpand, Str: strings.Join(all, ",")})
	_ = c.reg.Set(cursorKey, "", regVal{Type: regSZ, Str: schemeName})
	_ = c.reg.Set(cursorKey, "Scheme Source", regVal{Type: regDword, Num: 1})
	return c.reload()
}

func windowsDefaults() map[string]regVal {
	m := map[string]regVal{"": {Type: regSZ, Str: "Windows Default"}, "Scheme Source": {Type: regDword, Num: 2}}
	for _, r := range cursorRoles {
		p := ""
		if r.windows != "" {
			p = `%SystemRoot%\cursors\` + r.windows
		}
		m[r.reg] = regVal{Type: regExpand, Str: p}
	}
	return m
}

// Restore brings back the pointers used before Apply. If those were the same
// pack installed by its old Install.inf, it goes to the Windows ones instead.
func (c *cursorPack) Restore() error {
	want := windowsDefaults()
	if b, err := os.ReadFile(c.backup); err == nil {
		var m map[string]regVal
		if json.Unmarshal(b, &m) == nil && len(m) > 0 && !strings.Contains(strings.ToLower(m["Arrow"].Str), "goofy googly") {
			want = m
		}
	}
	var errs []error
	for _, n := range savedNames() {
		if v, ok := want[n]; ok {
			errs = append(errs, c.reg.Set(cursorKey, n, v))
		} else if _, ok := c.reg.Get(cursorKey, n); ok {
			errs = append(errs, c.reg.Delete(cursorKey, n))
		}
	}
	if _, ok := c.reg.Get(schemesKey, schemeName); ok {
		errs = append(errs, c.reg.Delete(schemesKey, schemeName))
	}
	return errors.Join(append(errs, c.reload())...)
}
