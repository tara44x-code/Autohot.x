package main

import (
	"bytes"
	"encoding/binary"
)

// Windows refuses large animated pointers: a valid 2.1 MB .ani failed to load
// on a real computer where a 0.5 MB one with the same layout worked. Packs made
// for sharp screens repeat every frame in five sizes, so the biggest go first.
const cursorBudget = 500 << 10

// slimCursor returns the richest version of a .cur or .ani within the budget.
func slimCursor(b []byte) []byte {
	if len(b) <= cursorBudget {
		return b
	}
	best := b
	for _, side := range []int{128, 96, 64, 48, 32} {
		var s []byte
		if string(b[:4]) == "RIFF" {
			s = trimANI(b, side)
		} else {
			s = trimCUR(b, side)
		}
		if s != nil && len(s) < len(best) {
			best = s
		}
		if len(best) <= cursorBudget {
			break
		}
	}
	return best
}

// trimCUR keeps only the pictures up to side pixels, or the smallest one.
func trimCUR(b []byte, side int) []byte {
	le := binary.LittleEndian
	if len(b) < 22 || le.Uint16(b) != 0 {
		return nil
	}
	type pic struct {
		entry, data []byte
		w           int
	}
	var keep []pic
	var least *pic
	for i := 0; i < int(le.Uint16(b[4:])); i++ {
		if 22+16*i > len(b) {
			return nil
		}
		e := b[6+16*i : 22+16*i]
		n, off := int64(le.Uint32(e[8:])), int64(le.Uint32(e[12:]))
		if n == 0 || off+n > int64(len(b)) {
			return nil
		}
		p := pic{e, b[off : off+n], int(e[0])}
		if p.w == 0 {
			p.w = 256
		}
		if least == nil || p.w < least.w {
			least = &p
		}
		if p.w <= side {
			keep = append(keep, p)
		}
	}
	if least == nil {
		return nil
	}
	if len(keep) == 0 {
		keep = []pic{*least}
	}
	out := append([]byte{}, b[:4]...)
	out = le.AppendUint16(out, uint16(len(keep)))
	off := 6 + 16*len(keep)
	for _, p := range keep {
		out = append(out, p.entry[:12]...)
		out = le.AppendUint32(out, uint32(off))
		off += len(p.data)
	}
	for _, p := range keep {
		out = append(out, p.data...)
	}
	return out
}

// riffChunks walks the chunks of b and stops at the first broken one.
func riffChunks(b []byte, f func(id string, d []byte)) {
	for len(b) >= 8 {
		n := int64(binary.LittleEndian.Uint32(b[4:]))
		if 8+n > int64(len(b)) {
			return
		}
		f(string(b[:4]), b[8:8+n])
		b = b[min(8+n+n&1, int64(len(b))):]
	}
}

func chunk(id string, d []byte) []byte {
	out := binary.LittleEndian.AppendUint32([]byte(id), uint32(len(d)))
	out = append(out, d...)
	if len(d)&1 == 1 {
		out = append(out, 0)
	}
	return out
}

func aniFrames(b []byte) (frames [][]byte, rest []byte) {
	if len(b) < 12 || string(b[:4]) != "RIFF" || string(b[8:12]) != "ACON" {
		return
	}
	riffChunks(b[12:], func(id string, d []byte) {
		switch {
		case id == "LIST" && bytes.HasPrefix(d, []byte("fram")):
			riffChunks(d[4:], func(id string, d []byte) {
				if id == "icon" {
					frames = append(frames, d)
				}
			})
		case id == "anih" || id == "rate" || id == "seq ":
			rest = append(rest, chunk(id, d)...)
		}
	})
	return
}

func trimANI(b []byte, side int) []byte {
	frames, rest := aniFrames(b)
	if len(frames) == 0 {
		return nil
	}
	list := []byte("fram")
	for _, f := range frames {
		s := trimCUR(f, side)
		if s == nil {
			return nil
		}
		list = append(list, chunk("icon", s)...)
	}
	body := append([]byte("ACON"), rest...)
	return chunk("RIFF", append(body, chunk("LIST", list)...))
}

// stillCursor is the last resort: the first frame as an ordinary pointer.
func stillCursor(b []byte) []byte {
	frames, _ := aniFrames(b)
	if len(frames) == 0 {
		return nil
	}
	s := trimCUR(frames[0], 128)
	if s != nil {
		s[2] = 2 // some makers store frames as icons
	}
	return s
}

// prepareCursors writes the versions Windows will be pointed at and returns
// their paths. opens reports whether Windows can really load a file.
func prepareCursors(dir string, p *Pack, read func(string) ([]byte, error), write func(string, []byte) error, opens func(string) bool, join func(...string) string) (files map[string]string, still, failed []string) {
	files = map[string]string{}
	for _, r := range cursorRoles {
		f := p.Cursors[r.reg]
		if f == "" {
			continue
		}
		b, err := read(join(dir, "cur", f))
		if err != nil {
			failed = append(failed, r.ar)
			continue
		}
		slim := join(dir, "live", f)
		if write(slim, slimCursor(b)) == nil && opens(slim) {
			files[r.reg] = slim
			continue
		}
		flat := join(dir, "live", r.reg+"-still.cur")
		if s := stillCursor(b); s != nil && write(flat, s) == nil && opens(flat) {
			files[r.reg] = flat
			still = append(still, r.ar)
			continue
		}
		failed = append(failed, r.ar)
	}
	return
}
