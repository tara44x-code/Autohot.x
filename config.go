package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type Config struct {
	Enabled         bool `json:"enabled"`
	PauseFullscreen bool `json:"pauseFullscreen"`

	Effects string `json:"effects"` // pack whose effects and sounds play
	Cursors string `json:"cursors"` // pack whose pointers are installed, "" = Windows

	Trail      bool `json:"trail"`
	OnlyArrow  bool `json:"onlyArrow"`
	TrailSize  int  `json:"trailSize"` // percent
	Spacing    int  `json:"spacing"`   // pixels between particles
	ClickSize  int  `json:"clickSize"`
	Follow     bool `json:"follow"` // word or picture that floats beside the pointer
	Sleep      bool `json:"sleep"`
	SleepSize  int  `json:"sleepSize"`
	SleepAfter int  `json:"sleepAfter"` // seconds

	Hotkey    string   `json:"hotkey"` // switches the effects on and off
	Updates   bool     `json:"updates"`
	Daily     bool     `json:"daily"`
	DailyDate string   `json:"dailyDate"`
	Exclude   []string `json:"exclude"` // exe names in which the effects rest

	Sound  bool `json:"sound"`
	Volume int  `json:"volume"` // percent
}

func defaultConfig() Config {
	return Config{Enabled: true, PauseFullscreen: true, Effects: builtinID,
		Trail: true, OnlyArrow: true, TrailSize: 100, Spacing: 14, ClickSize: 100,
		Follow: true, Sleep: true, SleepSize: 100, SleepAfter: 4, Sound: true, Volume: 60, Exclude: []string{}}
}

// exeName reduces "C:\Games\Foo.EXE" or "foo" to "foo.exe".
func exeName(s string) string {
	s = strings.ToLower(strings.Trim(strings.TrimSpace(s), `"`))
	s = strings.TrimSpace(s[strings.LastIndexAny(s, `\/`)+1:])
	if s == "" || len(s) > 120 || strings.ContainsAny(s, `<>:"|?*`) {
		return ""
	}
	if !strings.HasSuffix(s, ".exe") {
		s += ".exe"
	}
	return s
}

func clamp(v, lo, hi int) int { return min(max(v, lo), hi) }

func (c *Config) normalize() {
	c.TrailSize = clamp(c.TrailSize, 50, 200)
	c.ClickSize = clamp(c.ClickSize, 50, 200)
	c.SleepSize = clamp(c.SleepSize, 50, 200)
	c.Spacing = clamp(c.Spacing, 6, 60)
	c.SleepAfter = clamp(c.SleepAfter, 2, 120)
	c.Volume = clamp(c.Volume, 0, 100)
	seen := []string{}
	for _, e := range c.Exclude {
		if e = exeName(e); e != "" && !slices.Contains(seen, e) && len(seen) < 50 {
			seen = append(seen, e)
		}
	}
	c.Exclude = seen
	if c.Effects == "" {
		c.Effects = builtinID
	}
}

// loadConfig never fails: a damaged file is set aside and defaults are used.
// Keys missing from an older file keep their default values.
func loadConfig(path string) (Config, string) {
	c := defaultConfig()
	b, err := os.ReadFile(path)
	if err != nil {
		return c, ""
	}
	if err := json.Unmarshal(b, &c); err != nil {
		bad := path + ".bad-" + time.Now().Format("20060102-150405")
		_ = os.Rename(path, bad)
		return defaultConfig(), "ملف الإعدادات كان تالف، فرجعت الإعدادات الافتراضية."
	}
	c.normalize()
	return c, ""
}

func writeFileAtomic(path string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, b)
}
