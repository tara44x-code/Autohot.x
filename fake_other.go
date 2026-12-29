//go:build !windows

package main

import (
	"errors"
	"fmt"
	"os"
)

// Stand-in for Windows, used only to test the settings page.
type fake struct {
	auto, old bool
	cursors   string
	played    int
	cfg       Config
	px, told  int
	hot       string
	fx        *FX
}

func (f *fake) Autostart() bool                        { return f.auto }
func (f *fake) SetAutostart(on bool) error             { f.auto = on; return nil }
func (f *fake) ApplyCursors(dir string, p *Pack) error { f.cursors = p.ID; return nil }
func (f *fake) RestoreCursors() error                  { f.cursors = ""; return nil }
func (f *fake) OldScriptRunning() bool                 { return f.old }
func (f *fake) Changed(c Config, fx *FX)               { f.cfg, f.fx = c, fx }
func (f *fake) Play(pcm []byte)                        { f.played++; fmt.Println("play", len(pcm)) }
func (f *fake) PointerSize() int                       { return max(f.px, 32) }
func (f *fake) SetPointerSize(n int) error             { f.px = n; return nil }
func (f *fake) SetHotkey(s string) error {
	if s == "Ctrl+Alt+Z" {
		return errors.New("هذا الاختصار مستخدم من برنامج ثاني. اختار غيره")
	}
	f.hot = s
	return nil
}
func (f *fake) Apps() []AppInfo {
	return []AppInfo{{"photoshop.exe", "Adobe Photoshop"}, {"game.exe", "My <b>Game</b>"}}
}
func (f *fake) Notify(t, text string) { f.told++ }
func (f *fake) Quit()                 { os.Exit(0) }

func main() {
	a := newApp(&fake{}, os.Args[1])
	if err := a.listen("127.0.0.1:0"); err != nil {
		panic(err)
	}
	fmt.Println(a.url())
	select {}
}
