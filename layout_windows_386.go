package main

import "unsafe"

// Compile-time proof that these match the 32-bit Windows SDK layouts.
var (
	_ [48]byte  = [unsafe.Sizeof(wndClassEx{})]byte{}
	_ [28]byte  = [unsafe.Sizeof(msgT{})]byte{}
	_ [12]byte  = [unsafe.Sizeof(rawInputDevice{})]byte{}
	_ [40]byte  = [unsafe.Sizeof(rawMouse{})]byte{}
	_ [20]byte  = [unsafe.Offsetof(rawMouse{}.Buttons)]byte{}
	_ [16]byte  = [unsafe.Offsetof(rawMouse{}.Flags)]byte{}
	_ [20]byte  = [unsafe.Sizeof(cursorInfo{})]byte{}
	_ [32]byte  = [unsafe.Sizeof(waveHdr{})]byte{}
	_ [956]byte = [unsafe.Sizeof(notifyIconData{})]byte{}
	_ [40]byte  = [unsafe.Sizeof(monitorInfo{})]byte{}
	_ [40]byte  = [unsafe.Sizeof(bitmapInfoHeader{})]byte{}
)
