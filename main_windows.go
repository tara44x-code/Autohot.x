package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	advapi32 = syscall.NewLazyDLL("advapi32.dll")

	pRegisterClassEx       = user32.NewProc("RegisterClassExW")
	pCreateWindowEx        = user32.NewProc("CreateWindowExW")
	pDefWindowProc         = user32.NewProc("DefWindowProcW")
	pDestroyWindow         = user32.NewProc("DestroyWindow")
	pGetMessage            = user32.NewProc("GetMessageW")
	pTranslateMessage      = user32.NewProc("TranslateMessage")
	pDispatchMessage       = user32.NewProc("DispatchMessageW")
	pPostQuitMessage       = user32.NewProc("PostQuitMessage")
	pPostMessage           = user32.NewProc("PostMessageW")
	pFindWindow            = user32.NewProc("FindWindowW")
	pFindWindowEx          = user32.NewProc("FindWindowExW")
	pGetWindowText         = user32.NewProc("GetWindowTextW")
	pGetClassName          = user32.NewProc("GetClassNameW")
	pSetTimer              = user32.NewProc("SetTimer")
	pKillTimer             = user32.NewProc("KillTimer")
	pGetCursorPos          = user32.NewProc("GetCursorPos")
	pGetCursorInfo         = user32.NewProc("GetCursorInfo")
	pLoadCursor            = user32.NewProc("LoadCursorW")
	pLoadCursorFromFile    = user32.NewProc("LoadCursorFromFileW")
	pDestroyCursor         = user32.NewProc("DestroyCursor")
	pLoadIcon              = user32.NewProc("LoadIconW")
	pLoadImage             = user32.NewProc("LoadImageW")
	pGetSystemMetrics      = user32.NewProc("GetSystemMetrics")
	pSetWindowPos          = user32.NewProc("SetWindowPos")
	pShowWindow            = user32.NewProc("ShowWindow")
	pUpdateLayeredWindow   = user32.NewProc("UpdateLayeredWindow")
	pMonitorFromPoint      = user32.NewProc("MonitorFromPoint")
	pMonitorFromWindow     = user32.NewProc("MonitorFromWindow")
	pGetMonitorInfo        = user32.NewProc("GetMonitorInfoW")
	pGetForegroundWindow   = user32.NewProc("GetForegroundWindow")
	pSetForegroundWindow   = user32.NewProc("SetForegroundWindow")
	pGetWindowRect         = user32.NewProc("GetWindowRect")
	pGetWindowLongPtr      = user32.NewProc("GetWindowLongW")
	pRegisterRawInput      = user32.NewProc("RegisterRawInputDevices")
	pGetRawInputData       = user32.NewProc("GetRawInputData")
	pRegisterWindowMessage = user32.NewProc("RegisterWindowMessageW")
	pCreatePopupMenu       = user32.NewProc("CreatePopupMenu")
	pAppendMenu            = user32.NewProc("AppendMenuW")
	pTrackPopupMenu        = user32.NewProc("TrackPopupMenu")
	pDestroyMenu           = user32.NewProc("DestroyMenu")
	pSystemParametersInfo  = user32.NewProc("SystemParametersInfoW")
	pSetProcessDpiCtx      = user32.NewProc("SetProcessDpiAwarenessContext")
	pRegisterHotKey        = user32.NewProc("RegisterHotKey")
	pUnregisterHotKey      = user32.NewProc("UnregisterHotKey")
	pSendMessageTimeout    = user32.NewProc("SendMessageTimeoutW")
	pIsWindowVisible       = user32.NewProc("IsWindowVisible")
	pIsIconic              = user32.NewProc("IsIconic")
	pAllowSetForeground    = user32.NewProc("AllowSetForegroundWindow")
	pGetWindowThreadPID    = user32.NewProc("GetWindowThreadProcessId")
	pOpenProcess           = kernel32.NewProc("OpenProcess")
	pCloseHandle           = kernel32.NewProc("CloseHandle")
	pQueryImageName        = kernel32.NewProc("QueryFullProcessImageNameW")
	pMessageBox            = user32.NewProc("MessageBoxW")

	pCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	pCreateDIBSection   = gdi32.NewProc("CreateDIBSection")
	pSelectObject       = gdi32.NewProc("SelectObject")
	pDeleteObject       = gdi32.NewProc("DeleteObject")

	pShellNotifyIcon  = shell32.NewProc("Shell_NotifyIconW")
	pShellExecute     = shell32.NewProc("ShellExecuteW")
	pSHQueryUserState = shell32.NewProc("SHQueryUserNotificationState")

	pGetModuleHandle = kernel32.NewProc("GetModuleHandleW")
	pCreateMutex     = kernel32.NewProc("CreateMutexW")

	pRegGetValue       = advapi32.NewProc("RegGetValueW")
	pRegSetKeyValue    = advapi32.NewProc("RegSetKeyValueW")
	pRegDeleteKeyValue = advapi32.NewProc("RegDeleteKeyValueW")
)

type point struct{ X, Y int32 }
type size struct{ W, H int32 }
type rect struct{ L, T, R, B int32 }
type wndClassEx struct {
	Size, Style         uint32
	WndProc             uintptr
	ClsExtra, WndExtra  int32
	Instance, Icon      uintptr
	Cursor, Background  uintptr
	MenuName, ClassName *uint16
	IconSm              uintptr
}
type msgT struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}
type rawInputDevice struct {
	Page, Usage uint16
	Flags       uint32
	Hwnd        uintptr
}
type rawMouse struct { // RAWINPUTHEADER followed by RAWMOUSE
	Type, Size     uint32
	Device, WParam uintptr
	Flags, _       uint16
	Buttons, Data  uint16
	Raw            uint32
	LastX, LastY   int32
	Extra          uint32
}
type cursorInfo struct {
	Size, Flags uint32
	Cursor      uintptr
	Pt          point
}
type monitorInfo struct {
	Size          uint32
	Monitor, Work rect
	Flags         uint32
}
type bitmapInfoHeader struct {
	Size               uint32
	W, H               int32
	Planes, BitCount   uint16
	Compression, Image uint32
	XPels, YPels       int32
	ClrUsed, ClrImp    uint32
}
type notifyIconData struct {
	Size             uint32
	Hwnd             uintptr
	ID, Flags        uint32
	CallbackMessage  uint32
	Icon             uintptr
	Tip              [128]uint16
	State, StateMask uint32
	Info             [256]uint16
	Version          uint32
	InfoTitle        [64]uint16
	InfoFlags        uint32
	GUID             [16]byte
	BalloonIcon      uintptr
}

const (
	wmDestroy       = 0x0002
	wmClose         = 0x0010
	wmEndSession    = 0x0016
	wmDisplayChange = 0x007E
	wmInput         = 0x00FF
	wmTimer         = 0x0113
	wmLButtonUp     = 0x0202
	wmRButtonUp     = 0x0205
	wmTray          = 0x8001 // WM_APP+1
	wmConfig        = 0x8002
	wmOpen          = 0x8003
	wmSetHotkey     = 0x8004
	wmHotkey        = 0x0312

	timerTick = 1
	timerTray = 2

	menuOpen   = 1
	menuToggle = 2
	menuQuit   = 3

	className = "AutohotXHidden"
)

func u16(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil { // only a NUL byte can cause this
		p, _ = syscall.UTF16PtrFromString("")
	}
	return p
}

// ---------- Registry (current user only) ----------

type hkcu struct{}

func (hkcu) Get(key, name string) (regVal, bool) {
	const rtAny, noExpand = 0xFFFF, 0x10000000
	var typ, n uint32
	k, v := u16(key), u16(name)
	r, _, _ := pRegGetValue.Call(uintptr(syscall.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(k)), uintptr(unsafe.Pointer(v)), rtAny|noExpand, uintptr(unsafe.Pointer(&typ)), 0, uintptr(unsafe.Pointer(&n)))
	if r != 0 {
		return regVal{}, false
	}
	buf := make([]uint16, n/2+2)
	n = uint32(len(buf) * 2)
	r, _, _ = pRegGetValue.Call(uintptr(syscall.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(k)), uintptr(unsafe.Pointer(v)), rtAny|noExpand, uintptr(unsafe.Pointer(&typ)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
	if r != 0 {
		return regVal{}, false
	}
	if typ == regDword {
		return regVal{Type: typ, Num: uint32(buf[0]) | uint32(buf[1])<<16}, true
	}
	return regVal{Type: typ, Str: syscall.UTF16ToString(buf)}, true
}

func (hkcu) Set(key, name string, v regVal) error {
	var r uintptr
	if v.Type == regDword {
		r, _, _ = pRegSetKeyValue.Call(uintptr(syscall.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(u16(key))), uintptr(unsafe.Pointer(u16(name))), regDword, uintptr(unsafe.Pointer(&v.Num)), 4)
	} else {
		s, err := syscall.UTF16FromString(v.Str)
		if err != nil {
			return err
		}
		r, _, _ = pRegSetKeyValue.Call(uintptr(syscall.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(u16(key))), uintptr(unsafe.Pointer(u16(name))), uintptr(v.Type), uintptr(unsafe.Pointer(&s[0])), uintptr(len(s)*2))
	}
	if r != 0 {
		return syscall.Errno(r)
	}
	return nil
}

func (hkcu) Delete(key, name string) error {
	r, _, _ := pRegDeleteKeyValue.Call(uintptr(syscall.HKEY_CURRENT_USER), uintptr(unsafe.Pointer(u16(key))), uintptr(unsafe.Pointer(u16(name))))
	if r != 0 && syscall.Errno(r) != syscall.ERROR_FILE_NOT_FOUND {
		return syscall.Errno(r)
	}
	return nil
}

func reloadCursors() error {
	const spiSetCursors = 0x57
	if r, _, err := pSystemParametersInfo.Call(spiSetCursors, 0, 0, 2); r == 0 {
		return err
	}
	return nil
}

// ---------- App ----------

type change struct {
	cfg Config
	fx  *FX
}

type win struct {
	opened  atomic.Int64 // when the settings were last launched
	scale   float64
	app     *app
	dir     string
	cursors cursorSetter
	hwnd    atomic.Uintptr
	pending atomic.Pointer[change]
	engine  *Engine
	inst    uintptr
	overlay uintptr
	dc, bmp uintptr
	bits    unsafe.Pointer
	bw, bh  int
	shown   bool
	timer   int
	start   time.Time
	tray    notifyIconData
	trayOK  bool
	tbMsg   uint32
	busyIDs map[uintptr]bool
	fsAt    int64
	fsOn    bool
}

const (
	runKey      = `Software\Microsoft\Windows\CurrentVersion\Run`
	approvedKey = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
	runName     = "Autohot.x"
)

func (w *win) installedExe() string { return filepath.Join(w.dir, "Autohot.x.exe") }
func (w *win) runCommand() string   { return `"` + w.installedExe() + `" --startup` }

func (w *win) Autostart() bool {
	v, ok := hkcu{}.Get(runKey, runName)
	if !ok || !strings.EqualFold(v.Str, w.runCommand()) {
		return false
	}
	// Task Manager records a user's "Disabled" here; odd first byte = off.
	if a, ok := (hkcu{}).Get(approvedKey, runName); ok && a.Str != "" && []rune(a.Str)[0]&1 == 1 {
		return false
	}
	return true
}

// installSelf keeps a copy at a fixed place, so autostart still works after
// the downloaded file is moved or deleted.
func (w *win) installSelf() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if strings.EqualFold(self, w.installedExe()) {
		return nil
	}
	b, err := os.ReadFile(self)
	if err != nil {
		return err
	}
	if old, err := os.ReadFile(w.installedExe()); err == nil && string(old) == string(b) {
		return nil
	}
	return writeFileAtomic(w.installedExe(), b)
}

func (w *win) SetAutostart(on bool) error {
	r := hkcu{}
	if !on {
		return r.Delete(runKey, runName)
	}
	if err := w.installSelf(); err != nil {
		return errors.New("ما كدرت أنسخ البرنامج: " + err.Error())
	}
	if err := r.Delete(approvedKey, runName); err != nil {
		return err
	}
	return r.Set(runKey, runName, regVal{Type: regSZ, Str: w.runCommand()})
}

func windowsOpens(path string) bool {
	f := u16(path)
	h, _, _ := pLoadImage.Call(0, uintptr(unsafe.Pointer(f)), 2, 0, 0, 0x10) // IMAGE_CURSOR, LR_LOADFROMFILE
	if h == 0 {
		h, _, _ = pLoadCursorFromFile.Call(uintptr(unsafe.Pointer(f)))
	}
	if h == 0 {
		return false
	}
	pDestroyCursor.Call(h)
	return true
}

func (w *win) ApplyCursors(dir string, p *Pack) error {
	defer w.forgetV1()
	files, still, failed := prepareCursors(dir, p, os.ReadFile, writeFileAtomic, windowsOpens, filepath.Join)
	if len(files) == 0 {
		return errors.New("وندوز ما كدر يفتح أي مؤشر من هذا البكج")
	}
	if err := w.cursors.Apply(files); err != nil {
		return errors.New("وندوز ما ركب المؤشرات: " + err.Error())
	}
	defer func() {
		if len(still) > 0 {
			w.app.notice = "هاي المؤشرات تركبت ثابتة بدون حركة، لأن وندوز ما يفتح ملفها المتحرك: " + strings.Join(still, "، ")
		}
		if len(failed) > 0 {
			w.app.notice = "هاي المؤشرات ما انفتحت، فبقت مال وندوز: " + strings.Join(failed, "، ")
		}
	}()
	if px := w.PointerSize(); px != 32 { // keep the chosen size with the new pointers
		pSystemParametersInfo.Call(0x2029, 0, uintptr(px), 1)
	}
	if v, ok := (hkcu{}).Get(cursorKey, "Arrow"); files["Arrow"] != "" && (!ok || !strings.HasPrefix(strings.ToLower(v.Str), strings.ToLower(dir))) {
		return errors.New("برنامج ثاني رجّع المؤشرات القديمة. أغلق أي برنامج مؤشرات وجرب مرة ثانية")
	}
	return nil
}
func (w *win) RestoreCursors() error {
	defer w.forgetV1()
	return w.cursors.Restore()
}

// forgetV1 clears what version 1.0 installed, once nothing points at it.
func (w *win) forgetV1() {
	old := filepath.Join(w.dir, "cursors")
	if v, ok := (hkcu{}).Get(cursorKey, "Arrow"); ok && !strings.HasPrefix(strings.ToLower(v.Str), strings.ToLower(old+`\`)) {
		_ = os.RemoveAll(old)
		_ = os.Remove(filepath.Join(w.dir, "previous-cursors.json"))
	}
}

const accessKey = `Software\Microsoft\Accessibility`

func (w *win) PointerSize() int {
	if v, ok := (hkcu{}).Get(cursorKey, "CursorBaseSize"); ok && v.Type == regDword && v.Num >= 32 && v.Num <= 256 {
		return int(v.Num)
	}
	return 32
}

// SetPointerSize does what the size slider in Windows Settings does: it stores
// both values and asks Windows (action 0x2029) to redraw the pointers.
func (w *win) SetPointerSize(px int) error {
	defer func() { pPostMessage.Call(w.hwnd.Load(), wmConfig, 0, 0) }()
	r := hkcu{}
	if err := r.Set(cursorKey, "CursorBaseSize", regVal{Type: regDword, Num: uint32(px)}); err != nil {
		return err
	}
	if err := r.Set(accessKey, "CursorSize", regVal{Type: regDword, Num: uint32((px-32)/16 + 1)}); err != nil {
		return err
	}
	if ok, _, _ := pSystemParametersInfo.Call(0x2029, 0, uintptr(px), 1); ok == 0 {
		return errors.New("انحفظ الحجم، بس وندوز ما طبقه هسه. سجل خروج وادخل من جديد")
	}
	return nil
}

func (w *win) Play(pcm []byte) { play(pcm) }

func (w *win) OldScriptRunning() bool {
	cls := u16("AutoHotkey")
	var h uintptr
	for i := 0; i < 200; i++ {
		h, _, _ = pFindWindowEx.Call(0, h, uintptr(unsafe.Pointer(cls)), 0)
		if h == 0 {
			return false
		}
		var b [512]uint16
		pGetWindowText.Call(h, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
		if strings.Contains(strings.ToLower(syscall.UTF16ToString(b[:])), "goofyeffects") {
			return true
		}
	}
	return false
}

// Both run on other goroutines, so they only post to the window's own thread.
func (w *win) Changed(c Config, fx *FX) {
	w.pending.Store(&change{c, fx})
	pPostMessage.Call(w.hwnd.Load(), wmConfig, 0, 0)
}
func (w *win) Quit() { pPostMessage.Call(w.hwnd.Load(), wmClose, 0, 0) }

// openUI shows the settings: the window already open if there is one, else a
// new one. Repeated clicks while it is still loading are ignored.
func (w *win) openUI() {
	go func() {
		if w.app.pages.open() && focusSettings() {
			return
		}
		now := time.Now().UnixMilli()
		last := w.opened.Load()
		if now-last < 6000 && !w.app.pages.open() || !w.opened.CompareAndSwap(last, now) {
			return
		}
		u := w.app.url()
		// Edge ships with Windows and can show the page as a plain window.
		r, _, _ := pShellExecute.Call(0, uintptr(unsafe.Pointer(u16("open"))), uintptr(unsafe.Pointer(u16("msedge.exe"))), uintptr(unsafe.Pointer(u16("--app="+u+" --window-size=980,900"))), 0, 1)
		if r <= 32 {
			pShellExecute.Call(0, uintptr(unsafe.Pointer(u16("open"))), uintptr(unsafe.Pointer(u16(u))), 0, 0, 1)
		}
		for i := 0; i < 5; i++ { // sweep up any window the new one replaced
			time.Sleep(2 * time.Second)
			closeSettings(deadTitle)
		}
	}()
}

func windowTitle(h uintptr) string {
	var b [256]uint16
	pGetWindowText.Call(h, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	return syscall.UTF16ToString(b[:])
}

func focusSettings() bool {
	cls := u16("Chrome_WidgetWin_1") // Edge, Chrome and similar browsers
	var h uintptr
	for i := 0; i < 1000; i++ {
		if h, _, _ = pFindWindowEx.Call(0, h, uintptr(unsafe.Pointer(cls)), 0); h == 0 {
			return false
		}
		if v, _, _ := pIsWindowVisible.Call(h); v == 0 || !strings.HasPrefix(windowTitle(h), "Autohot.x") {
			continue
		}
		if m, _, _ := pIsIconic.Call(h); m != 0 {
			pShowWindow.Call(h, 9) // SW_RESTORE
		}
		pSetForegroundWindow.Call(h)
		return true
	}
	return false
}

// deadTitle is what a page calls itself once it is of no more use; browsers
// often refuse to let a page close its own window.
const deadTitle = "مغلق - Autohot.x"

// closeSettings shuts the settings window even when it is minimised. Only an
// exact title counts: an ordinary browser window, which may hold other tabs,
// always has the browser's name after the page title.
func closeSettings(titles ...string) {
	cls := u16("Chrome_WidgetWin_1")
	var found []uintptr
	var h uintptr
	for i := 0; i < 1000; i++ {
		if h, _, _ = pFindWindowEx.Call(0, h, uintptr(unsafe.Pointer(cls)), 0); h == 0 {
			break
		}
		if v, _, _ := pIsWindowVisible.Call(h); v != 0 && slices.Contains(titles, windowTitle(h)) {
			found = append(found, h)
		}
	}
	for _, h := range found {
		pPostMessage.Call(h, wmClose, 0, 0)
	}
}

func exeOf(h uintptr) string {
	var pid uint32
	pGetWindowThreadPID.Call(h, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return ""
	}
	p, _, _ := pOpenProcess.Call(0x1000, 0, uintptr(pid)) // QUERY_LIMITED_INFORMATION
	if p == 0 {
		return ""
	}
	defer pCloseHandle.Call(p)
	var b [1024]uint16
	n := uint32(len(b))
	if r, _, _ := pQueryImageName.Call(p, 0, uintptr(unsafe.Pointer(&b[0])), uintptr(unsafe.Pointer(&n))); r == 0 {
		return ""
	}
	return exeName(syscall.UTF16ToString(b[:]))
}

func (w *win) Apps() []AppInfo {
	out := []AppInfo{}
	self, _ := os.Executable()
	seen := map[string]bool{"": true, exeName(self): true, "explorer.exe": true, "applicationframehost.exe": true, "textinputhost.exe": true, "systemsettings.exe": true}
	var h uintptr
	for i := 0; i < 3000; i++ {
		if h, _, _ = pFindWindowEx.Call(0, h, 0, 0); h == 0 {
			break
		}
		if v, _, _ := pIsWindowVisible.Call(h); v == 0 {
			continue
		}
		if t := windowTitle(h); t != "" && !strings.HasPrefix(t, "Autohot.x") {
			if e := exeOf(h); !seen[e] {
				seen[e] = true
				out = append(out, AppInfo{e, t})
			}
		}
	}
	return out
}

// SetHotkey is called from other goroutines, but Windows ties a hotkey to the
// window's own thread, so the work is handed over and its result awaited.
func (w *win) SetHotkey(combo string) error {
	mods, vk := 0, 0
	if combo != "" {
		var err error
		if mods, vk, _, err = parseHotkey(combo); err != nil {
			return err
		}
	}
	var res uintptr
	r, _, _ := pSendMessageTimeout.Call(w.hwnd.Load(), wmSetHotkey, uintptr(mods), uintptr(vk), 2, 3000, uintptr(unsafe.Pointer(&res)))
	if r == 0 || res != 1 {
		return errors.New("هذا الاختصار مستخدم من برنامج ثاني. اختار غيره")
	}
	return nil
}

func (w *win) bindHotkey(mods, vk uintptr) uintptr {
	h := w.hwnd.Load()
	pUnregisterHotKey.Call(h, 1)
	if vk == 0 {
		return 1
	}
	r, _, _ := pRegisterHotKey.Call(h, 1, mods|0x4000, vk) // NOREPEAT
	return min(r, 1)
}

// toggle runs off the window thread, which must stay free to answer others.
func (w *win) toggle() {
	go func() {
		if err := w.app.update(func(c *Config) { c.Enabled = !c.Enabled }); err != nil {
			alert(err.Error())
			return
		}
		w.app.pages.refresh()
	}()
}

// Notify shows a normal Windows notification from the tray icon.
func (w *win) Notify(title, text string) {
	n := notifyIconData{Size: uint32(unsafe.Sizeof(notifyIconData{})), Hwnd: w.hwnd.Load(), ID: 1, Flags: 0x10, InfoFlags: 1}
	copy(n.InfoTitle[:63], syscall.StringToUTF16(title))
	copy(n.Info[:255], syscall.StringToUTF16(text))
	pShellNotifyIcon.Call(1, uintptr(unsafe.Pointer(&n)))
}

func (w *win) now() int64 { return time.Since(w.start).Milliseconds() }

func toRect(r rect) Rect { return Rect{int(r.L), int(r.T), int(r.R), int(r.B)} }

func monitorRect(h uintptr) rect {
	mi := monitorInfo{Size: 40}
	pGetMonitorInfo.Call(h, uintptr(unsafe.Pointer(&mi)))
	return mi.Monitor
}

// A POINT goes by value: one register on 64-bit, two stack slots on 32-bit.
func monitorAt(p point) uintptr {
	var m uintptr
	if unsafe.Sizeof(m) == 8 {
		m, _, _ = pMonitorFromPoint.Call(uintptr(uint64(uint32(p.X))|uint64(uint32(p.Y))<<32), 2)
	} else {
		m, _, _ = pMonitorFromPoint.Call(uintptr(p.X), uintptr(p.Y), 2)
	}
	return m
}

func fullscreen() bool {
	var st uint32
	if r, _, _ := pSHQueryUserState.Call(uintptr(unsafe.Pointer(&st))); r == 0 && st == 3 { // exclusive Direct3D game
		return true
	}
	h, _, _ := pGetForegroundWindow.Call()
	if h == 0 {
		return false
	}
	var cls [64]uint16
	pGetClassName.Call(h, uintptr(unsafe.Pointer(&cls[0])), uintptr(len(cls)))
	switch syscall.UTF16ToString(cls[:]) {
	case "Progman", "WorkerW", "Shell_TrayWnd", "XamlExplorerHostIslandWindow", "Windows.UI.Core.CoreWindow", className:
		return false
	}
	style, _, _ := pGetWindowLongPtr.Call(h, ^uintptr(15)) // GWL_STYLE = -16
	if style&0x00C00000 == 0x00C00000 {                    // has a title bar: only maximised
		return false
	}
	var wr rect
	if r, _, _ := pGetWindowRect.Call(h, uintptr(unsafe.Pointer(&wr))); r == 0 {
		return false
	}
	m, _, _ := pMonitorFromWindow.Call(h, 2)
	mr := monitorRect(m)
	return mr.R > mr.L && wr.L <= mr.L && wr.T <= mr.T && wr.R >= mr.R && wr.B >= mr.B
}

func (w *win) excluded() bool {
	if len(w.engine.cfg.Exclude) == 0 {
		return false
	}
	h, _, _ := pGetForegroundWindow.Call()
	return h != 0 && slices.Contains(w.engine.cfg.Exclude, exeOf(h))
}

func (w *win) input() (Input, bool) {
	var p point
	if r, _, _ := pGetCursorPos.Call(uintptr(unsafe.Pointer(&p))); r == 0 { // locked screen or UAC prompt
		return Input{}, false
	}
	now := w.now()
	if now-w.fsAt >= 500 || w.fsAt == 0 {
		w.fsAt = now
		w.fsOn = w.engine.cfg.PauseFullscreen && fullscreen() || w.excluded()
	}
	ci := cursorInfo{Size: uint32(unsafe.Sizeof(cursorInfo{}))}
	pGetCursorInfo.Call(uintptr(unsafe.Pointer(&ci)))
	m := monitorAt(p)
	return Input{Now: now, X: int(p.X), Y: int(p.Y), Arrow: ci.Flags&1 != 0 && !w.busyIDs[ci.Cursor],
		Hidden: w.fsOn || !w.engine.cfg.Enabled, Screen: toRect(monitorRect(m)), Scale: w.scale}, true
}

func (w *win) tick() {
	in, ok := w.input()
	if !ok {
		w.hide()
		w.setTimer(500)
		return
	}
	w.engine.Tick(in)
	if w.engine.fellAsleep {
		play(w.engine.fx.Audio["sleep"])
	}
	w.paint(in.Now)
	n := w.engine.NextTick(in.Now)
	if !w.engine.cfg.Enabled {
		n = 0
	}
	w.setTimer(n)
}

func (w *win) setTimer(ms int) {
	if ms == w.timer {
		return
	}
	w.timer = ms
	if ms == 0 {
		pKillTimer.Call(w.hwnd.Load(), timerTick)
	} else {
		pSetTimer.Call(w.hwnd.Load(), timerTick, uintptr(ms), 0)
	}
}

func (w *win) hide() {
	if w.shown {
		pShowWindow.Call(w.overlay, 0)
		w.shown = false
	}
}

func (w *win) ensureBitmap(bw, bh int) bool {
	if w.bmp != 0 && bw <= w.bw && bh <= w.bh {
		return true
	}
	bw, bh = (max(bw, w.bw)+127)&^127, (max(bh, w.bh)+127)&^127
	bi := bitmapInfoHeader{Size: 40, W: int32(bw), H: -int32(bh), Planes: 1, BitCount: 32}
	var bits unsafe.Pointer
	b, _, _ := pCreateDIBSection.Call(w.dc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if b == 0 || bits == nil {
		return false
	}
	pSelectObject.Call(w.dc, b)
	if w.bmp != 0 {
		pDeleteObject.Call(w.bmp)
	}
	w.bmp, w.bits, w.bw, w.bh = b, bits, bw, bh
	return true
}

func (w *win) paint(now int64) {
	b := w.engine.Bounds(now)
	if b.Empty() || !w.ensureBitmap(b.W(), b.H()) {
		w.hide()
		return
	}
	stride := w.bw * 4
	w.engine.Render(now, unsafe.Slice((*byte)(w.bits), stride*w.bh), stride, b)
	pos, sz, src := point{int32(b.X0), int32(b.Y0)}, size{int32(b.W()), int32(b.H())}, point{}
	blendFn := uint32(255<<16 | 1<<24)
	pUpdateLayeredWindow.Call(w.overlay, 0, uintptr(unsafe.Pointer(&pos)), uintptr(unsafe.Pointer(&sz)), w.dc, uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blendFn)), 2)
	if !w.shown { // once per effect: never fight other programs for the top
		const noSize, noMove, noActivate, showWindow = 1, 2, 0x10, 0x40
		pSetWindowPos.Call(w.overlay, ^uintptr(0), 0, 0, 0, 0, noSize|noMove|noActivate|showWindow)
		w.shown = true
	}
}

func (w *win) rawInput(lp uintptr) {
	var ri rawMouse
	n := uint32(unsafe.Sizeof(ri))
	r, _, _ := pGetRawInputData.Call(lp, 0x10000003, uintptr(unsafe.Pointer(&ri)), uintptr(unsafe.Pointer(&n)), unsafe.Offsetof(ri.Flags))
	// While hidden (a fullscreen game) the 500 ms timer decides when to come back.
	if int32(r) <= 0 || ri.Type != 0 || !w.engine.cfg.Enabled || w.engine.hidden {
		return
	}
	left, right := "left", "right"
	if s, _, _ := pGetSystemMetrics.Call(23); s != 0 { // left-handed mouse setting
		left, right = right, left
	}
	btn := ""
	switch {
	case ri.Buttons&0x01 != 0:
		btn = left
	case ri.Buttons&0x04 != 0:
		btn = right
	case ri.Buttons&0x10 != 0:
		btn = "middle"
	}
	if btn != "" {
		w.fsAt = 0 // look again now: a game may have just opened or closed
		if in, ok := w.input(); ok {
			w.engine.Tick(in)
			if w.engine.Click(btn, in.X, in.Y, in.Now) {
				play(w.engine.fx.Audio[btn])
			}
			w.paint(in.Now)
		}
	}
	if btn != "" || w.timer == 0 || w.timer > 15 {
		w.setTimer(15)
	}
}

func (w *win) addTray() {
	const add, setTip = 0, 7 // NIF_MESSAGE|NIF_ICON|NIF_TIP
	w.tray.Flags = setTip
	r, _, _ := pShellNotifyIcon.Call(add, uintptr(unsafe.Pointer(&w.tray)))
	w.trayOK = r != 0
	if !w.trayOK { // the taskbar may not be ready yet right after sign-in
		pSetTimer.Call(w.hwnd.Load(), timerTray, 3000, 0)
	}
}

func (w *win) menu() {
	h := w.hwnd.Load()
	m, _, _ := pCreatePopupMenu.Call()
	toggle := "إيقاف المؤثرات"
	if !w.engine.cfg.Enabled {
		toggle = "تشغيل المؤثرات"
	}
	pAppendMenu.Call(m, 0, menuOpen, uintptr(unsafe.Pointer(u16("الإعدادات"))))
	pAppendMenu.Call(m, 0, menuToggle, uintptr(unsafe.Pointer(u16(toggle))))
	pAppendMenu.Call(m, 0x800, 0, 0)
	pAppendMenu.Call(m, 0, menuQuit, uintptr(unsafe.Pointer(u16("خروج"))))
	var p point
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	pSetForegroundWindow.Call(h)
	id, _, _ := pTrackPopupMenu.Call(m, 0x0100|0x0002, uintptr(p.X), uintptr(p.Y), 0, h, 0) // RETURNCMD|RIGHTBUTTON
	pPostMessage.Call(h, 0, 0, 0)
	pDestroyMenu.Call(m)
	switch id {
	case menuOpen:
		w.openUI()
	case menuToggle:
		w.toggle()
	case menuQuit:
		pDestroyWindow.Call(h)
	}
}

func alert(s string) {
	pMessageBox.Call(0, uintptr(unsafe.Pointer(u16(s))), uintptr(unsafe.Pointer(u16("Autohot.x"))), 0x40|0x100000)
}

func (w *win) wndProc(h, m, wp, lp uintptr) uintptr {
	if h != w.hwnd.Load() || w.engine == nil {
		r, _, _ := pDefWindowProc.Call(h, m, wp, lp)
		return r
	}
	switch m {
	case wmTimer:
		if wp == timerTray {
			pKillTimer.Call(h, timerTray)
			w.addTray()
		} else {
			w.tick()
		}
		return 0
	case wmInput:
		w.rawInput(lp) // then DefWindowProc, which frees the input data
	case wmConfig:
		w.loadPointers()
		w.scale = float64(w.PointerSize()) / 32
		if c := w.pending.Swap(nil); c != nil {
			w.engine.set(c.cfg, c.fx)
			w.fsAt = 0
			w.setTimer(15)
		}
		return 0
	case wmSetHotkey:
		return w.bindHotkey(wp, lp)
	case wmHotkey:
		w.toggle()
		return 0
	case wmOpen:
		w.openUI()
		return 0
	case wmTray:
		switch lp & 0xFFFF {
		case wmLButtonUp:
			w.openUI()
		case wmRButtonUp:
			w.menu()
		}
		return 0
	case wmDisplayChange:
		w.hide()
	case wmClose:
		pDestroyWindow.Call(h)
		return 0
	case wmEndSession:
		if wp != 0 {
			pShellNotifyIcon.Call(2, uintptr(unsafe.Pointer(&w.tray)))
		}
	case wmDestroy:
		pShellNotifyIcon.Call(2, uintptr(unsafe.Pointer(&w.tray)))
		closeSettings("Autohot.x", deadTitle)
		w.app.pages.quit()
		pPostQuitMessage.Call(0)
		return 0
	default:
		if uint32(m) == w.tbMsg && w.tbMsg != 0 { // Explorer restarted
			w.addTray()
			return 0
		}
	}
	r, _, _ := pDefWindowProc.Call(h, m, wp, lp)
	return r
}

func (w *win) loadPointers() {
	// Every system pointer except the arrow; app-made pointers still count as normal.
	w.busyIDs = map[uintptr]bool{}
	for _, id := range []uintptr{32513, 32514, 32515, 32516, 32642, 32643, 32644, 32645, 32646, 32648, 32649, 32650, 32651, 32671, 32672} {
		if c, _, _ := pLoadCursor.Call(0, id); c != 0 {
			w.busyIDs[c] = true
		}
	}
}

func (w *win) run(startup bool) error {
	w.inst, _, _ = pGetModuleHandle.Call(0)
	name := u16(className)
	wc := wndClassEx{Size: uint32(unsafe.Sizeof(wndClassEx{})), WndProc: syscall.NewCallback(w.wndProc), Instance: w.inst, ClassName: name}
	if r, _, err := pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return err
	}
	// A hidden normal window (not message-only) so it hears TaskbarCreated.
	h, _, err := pCreateWindowEx.Call(0x80, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(u16("Autohot.x"))), 0x80000000, 0, 0, 0, 0, 0, 0, w.inst, 0)
	if h == 0 {
		return err
	}
	// LAYERED | TRANSPARENT | NOACTIVATE | TOPMOST | TOOLWINDOW: clicks go straight through.
	w.overlay, _, err = pCreateWindowEx.Call(0x80000|0x20|0x08000000|0x8|0x80, uintptr(unsafe.Pointer(name)), 0, 0x80000000, 0, 0, 0, 0, 0, 0, w.inst, 0)
	if w.overlay == 0 {
		return err
	}
	w.dc, _, _ = pCreateCompatibleDC.Call(0)

	w.loadPointers()
	w.scale = float64(w.PointerSize()) / 32
	msg, _, _ := pRegisterWindowMessage.Call(uintptr(unsafe.Pointer(u16("TaskbarCreated"))))
	w.tbMsg = uint32(msg)

	cfg := w.app.config()
	fx, ferr := w.app.effects(&cfg)
	if ferr != nil {
		return ferr
	}
	w.engine = newEngine(cfg, fx)
	w.hwnd.Store(h)

	const inputSink = 0x100
	rid := rawInputDevice{1, 2, inputSink, h}
	if r, _, err := pRegisterRawInput.Call(uintptr(unsafe.Pointer(&rid)), 1, unsafe.Sizeof(rid)); r == 0 {
		return err
	}

	cx, _, _ := pGetSystemMetrics.Call(49)
	icon, _, _ := pLoadImage.Call(w.inst, 1, 1, cx, cx, 0)
	if icon == 0 {
		icon, _, _ = pLoadIcon.Call(0, 32512)
	}
	w.tray = notifyIconData{Size: uint32(unsafe.Sizeof(notifyIconData{})), Hwnd: h, ID: 1, CallbackMessage: wmTray, Icon: icon}
	copy(w.tray.Tip[:], syscall.StringToUTF16("Autohot.x"))
	w.addTray()

	if err := w.app.listen("127.0.0.1:0"); err != nil {
		return err
	}
	if mods, vk, _, err := parseHotkey(w.app.config().Hotkey); err == nil && w.bindHotkey(uintptr(mods), uintptr(vk)) == 0 {
		w.app.warn("اختصار الكيبورد " + w.app.config().Hotkey + " مستخدم من برنامج ثاني. اختار غيره من قسم التشغيل.")
	}
	go w.app.background()
	if !startup {
		w.openUI()
	}
	w.setTimer(15)
	var m msgT
	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			time.Sleep(400 * time.Millisecond) // let the page hear the goodbye
			return nil
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func main() {
	runtime.LockOSThread()
	startup := len(os.Args) > 1 && os.Args[1] == "--startup"
	if pSetProcessDpiCtx.Find() == nil {
		pSetProcessDpiCtx.Call(^uintptr(3)) // PER_MONITOR_AWARE_V2 = -4
	}
	_, _, err := pCreateMutex.Call(0, 0, uintptr(unsafe.Pointer(u16(`Local\AutohotX-single`))))
	if err == syscall.ERROR_ALREADY_EXISTS {
		if !startup {
			if h, _, _ := pFindWindow.Call(uintptr(unsafe.Pointer(u16(className))), uintptr(unsafe.Pointer(u16("Autohot.x")))); h != 0 {
				pAllowSetForeground.Call(0xFFFFFFFF) // lets the running copy come to the front
				pPostMessage.Call(h, wmOpen, 0, 0)
			}
		}
		return
	}
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		alert("ما لكيت مجلد بيانات المستخدم LOCALAPPDATA")
		return
	}
	w := &win{dir: filepath.Join(base, "Autohot.x"), start: time.Now()}
	w.cursors = cursorSetter{hkcu{}, reloadCursors}
	w.app = newApp(w, w.dir)
	if w.Autostart() {
		_ = w.installSelf() // a newer download refreshes the autostart copy
	}
	if err := w.run(startup); err != nil {
		alert("ما كدر البرنامج يشتغل: " + err.Error())
		os.Exit(1)
	}
}
