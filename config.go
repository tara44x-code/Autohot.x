package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

type Config struct {
	Enabled         bool `json:"enabled"`
	PauseFullscreen bool `json:"pauseFullscreen"`

	Trail     bool `json:"trail"`
	Star      bool `json:"star"`
	Banana    bool `json:"banana"`
	Duck      bool `json:"duck"`
	Poof      bool `json:"poof"`
	OnlyArrow bool `json:"onlyArrow"`
	TrailSize int  `json:"trailSize"` // percent
	Spacing   int  `json:"spacing"`   // pixels between particles

	Left      bool `json:"left"`
	Right     bool `json:"right"`
	Middle    bool `json:"middle"`
	ClickSize int  `json:"clickSize"`

	Sleep      bool `json:"sleep"`
	SleepSize  int  `json:"sleepSize"`
	SleepAfter int  `json:"sleepAfter"` // seconds
}

// Same values as the original GoofyEffects script.
func defaultConfig() Config {
	return Config{Enabled: true, PauseFullscreen: true,
		Trail: true, Star: true, Banana: true, Duck: true, Poof: true, OnlyArrow: true, TrailSize: 100, Spacing: 14,
		Left: true, Right: true, Middle: true, ClickSize: 100,
		Sleep: true, SleepSize: 100, SleepAfter: 4}
}

func clamp(v, lo, hi int) int { return min(max(v, lo), hi) }

func (c *Config) normalize() {
	c.TrailSize = clamp(c.TrailSize, 50, 200)
	c.ClickSize = clamp(c.ClickSize, 50, 200)
	c.SleepSize = clamp(c.SleepSize, 50, 200)
	c.Spacing = clamp(c.Spacing, 6, 60)
	c.SleepAfter = clamp(c.SleepAfter, 2, 120)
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

func saveConfig(path string, c Config) error {
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, b)
}
