package main

import "unsafe"

// Compile-time proof that these match the 64-bit Windows SDK layouts.
var (
	_ [80]byte  = [unsafe.Sizeof(wndClassEx{})]byte{}
	_ [48]byte  = [unsafe.Sizeof(msgT{})]byte{}
	_ [16]byte  = [unsafe.Sizeof(rawInputDevice{})]byte{}
	_ [48]byte  = [unsafe.Sizeof(rawMouse{})]byte{}
	_ [28]byte  = [unsafe.Offsetof(rawMouse{}.Buttons)]byte{}
	_ [24]byte  = [unsafe.Offsetof(rawMouse{}.Flags)]byte{}
	_ [24]byte  = [unsafe.Sizeof(cursorInfo{})]byte{}
	_ [48]byte  = [unsafe.Sizeof(waveHdr{})]byte{}
	_ [976]byte = [unsafe.Sizeof(notifyIconData{})]byte{}
	_ [40]byte  = [unsafe.Sizeof(monitorInfo{})]byte{}
	_ [40]byte  = [unsafe.Sizeof(bitmapInfoHeader{})]byte{}
)
