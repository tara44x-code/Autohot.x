package main

import (
	"runtime"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var (
	winmm                 = syscall.NewLazyDLL("winmm.dll")
	pWaveOutOpen          = winmm.NewProc("waveOutOpen")
	pWaveOutPrepareHeader = winmm.NewProc("waveOutPrepareHeader")
	pWaveOutWrite         = winmm.NewProc("waveOutWrite")
	pWaveOutReset         = winmm.NewProc("waveOutReset")
	pWaveOutUnprepare     = winmm.NewProc("waveOutUnprepareHeader")
	pWaveOutClose         = winmm.NewProc("waveOutClose")
)

type waveFormat struct {
	Tag, Channels   uint16
	Rate, BytesPerS uint32
	Align, Bits, Cb uint16
}
type waveHdr struct {
	Data          uintptr
	Len, Recorded uint32
	User          uintptr
	Flags, Loops  uint32
	Next, Res     uintptr
}

var playing atomic.Int32

// play returns at once. Each sound has its own output, so quick clicks overlap.
func play(pcm []byte) {
	if len(pcm) == 0 {
		return
	}
	if playing.Add(1) > 6 {
		playing.Add(-1)
		return
	}
	go func() {
		defer playing.Add(-1)
		f := waveFormat{1, 2, 44100, 176400, 4, 16, 0}
		var h uintptr
		if r, _, _ := pWaveOutOpen.Call(uintptr(unsafe.Pointer(&h)), 0xFFFFFFFF, uintptr(unsafe.Pointer(&f)), 0, 0, 0); r != 0 {
			return // no sound device
		}
		defer pWaveOutClose.Call(h)
		var pin runtime.Pinner
		defer pin.Unpin()
		hdr := &waveHdr{Data: uintptr(unsafe.Pointer(&pcm[0])), Len: uint32(len(pcm))}
		pin.Pin(&pcm[0])
		pin.Pin(hdr)
		size := unsafe.Sizeof(*hdr)
		if r, _, _ := pWaveOutPrepareHeader.Call(h, uintptr(unsafe.Pointer(hdr)), size); r != 0 {
			return
		}
		if r, _, _ := pWaveOutWrite.Call(h, uintptr(unsafe.Pointer(hdr)), size); r == 0 {
			length := time.Duration(len(pcm)) * time.Second / 176400
			for end := time.Now().Add(length + 2*time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
				if atomic.LoadUint32(&hdr.Flags)&1 != 0 { // WHDR_DONE
					break
				}
			}
		}
		pWaveOutReset.Call(h)
		pWaveOutUnprepare.Call(h, uintptr(unsafe.Pointer(hdr)), size)
	}()
}
