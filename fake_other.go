//go:build !windows

package main

import (
	"fmt"
	"os"
)

// Stand-in for Windows, used only to test the settings page.
type fake struct{ auto, cur, old bool }

func (f *fake) Autostart() bool            { return f.auto }
func (f *fake) SetAutostart(on bool) error { f.auto = on; return nil }
func (f *fake) CursorsActive() bool        { return f.cur }
func (f *fake) SetCursors(on bool) error   { f.cur = on; return nil }
func (f *fake) OldScriptRunning() bool     { return f.old }
func (f *fake) ConfigChanged(Config)       {}
func (f *fake) Quit()                      { os.Exit(0) }

func main() {
	a := newApp(&fake{old: len(os.Args) > 2}, os.Args[1])
	if err := a.listen("127.0.0.1:0"); err != nil {
		panic(err)
	}
	fmt.Println(a.url())
	select {}
}
