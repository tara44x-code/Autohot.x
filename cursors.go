package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
)

const (
	cursorKey  = `Control Panel\Cursors`
	schemesKey = `Control Panel\Cursors\Schemes`
	schemeName = "Autohot.x"
	regSZ      = 1
	regExpand  = 2
	regDword   = 4
)

// Order matters: it is the order Windows uses inside a saved scheme.
var cursorRoles = []struct{ reg, windows, ar string }{
	{"Arrow", "aero_arrow.cur", "السهم العادي"}, {"Help", "aero_helpsel.cur", "المساعدة"},
	{"AppStarting", "aero_working.ani", "العمل بالخلفية"}, {"Wait", "aero_busy.ani", "الانشغال"},
	{"Crosshair", "", "الدقة"}, {"IBeam", "", "النص"}, {"NWPen", "aero_pen.cur", "القلم"},
	{"No", "aero_unavail.cur", "الممنوع"}, {"SizeNS", "aero_ns.cur", "تغيير الحجم العمودي"}, {"SizeWE", "aero_ew.cur", "تغيير الحجم الأفقي"},
	{"SizeNWSE", "aero_nwse.cur", "القطري الأول"}, {"SizeNESW", "aero_nesw.cur", "القطري الثاني"}, {"SizeAll", "aero_move.cur", "التحريك"},
	{"UpArrow", "aero_up.cur", "السهم البديل"}, {"Hand", "aero_link.cur", "الرابط"},
	{"Pin", "aero_pin.cur", "الموقع"}, {"Person", "aero_person.cur", "الشخص"},
}

type regVal struct {
	Type uint32
	Str  string
	Num  uint32
}

// registry covers HKEY_CURRENT_USER only, so no admin rights are ever needed.
type registry interface {
	Get(key, name string) (regVal, bool)
	Set(key, name string, v regVal) error
	Delete(key, name string) error
}

type cursorSetter struct {
	reg    registry
	reload func() error
}

func windowsCursor(file string) string {
	if file == "" {
		return ""
	}
	return `%SystemRoot%\cursors\` + file
}

// Apply installs a pack's pointers. Any it lacks use the Windows ones.
func (c cursorSetter) Apply(dir string, p *Pack) error {
	if len(p.Cursors) == 0 {
		return errors.New("هذا البكج ما بيه مؤشرات")
	}
	paths := make([]string, len(cursorRoles))
	for i, r := range cursorRoles {
		paths[i] = windowsCursor(r.windows)
		if f := p.Cursors[r.reg]; f != "" {
			paths[i] = filepath.Join(dir, "cur", filepath.Base(f))
			if _, err := os.Stat(paths[i]); err != nil {
				return errors.New("ملفات البكج ناقصة. احذفه وضيفه من جديد")
			}
		}
	}
	for i, r := range cursorRoles {
		if err := c.reg.Set(cursorKey, r.reg, regVal{Type: regExpand, Str: paths[i]}); err != nil {
			return errors.Join(err, c.Restore())
		}
	}
	_ = c.reg.Set(schemesKey, schemeName, regVal{Type: regExpand, Str: strings.Join(paths, ",")})
	_ = c.reg.Set(cursorKey, "", regVal{Type: regSZ, Str: schemeName})
	_ = c.reg.Set(cursorKey, "Scheme Source", regVal{Type: regDword, Num: 1})
	return c.reload()
}

// Restore always goes back to the pointers Windows ships with.
func (c cursorSetter) Restore() error {
	var errs []error
	for _, r := range cursorRoles {
		errs = append(errs, c.reg.Set(cursorKey, r.reg, regVal{Type: regExpand, Str: windowsCursor(r.windows)}))
	}
	errs = append(errs, c.reg.Set(cursorKey, "", regVal{Type: regSZ, Str: "Windows Default"}),
		c.reg.Set(cursorKey, "Scheme Source", regVal{Type: regDword, Num: 2}))
	for _, n := range []string{schemeName, "Autohot.x - Goofy Googly"} { // second name: version 1.0
		if _, ok := c.reg.Get(schemesKey, n); ok {
			errs = append(errs, c.reg.Delete(schemesKey, n))
		}
	}
	return errors.Join(append(errs, c.reload())...)
}

// ---------- Reading .cur and .ani pictures for the preview ----------

var errCursor = errors.New("cursor picture not readable")

func cursorImage(b []byte) (image.Image, error) {
	if len(b) > 12 && string(b[:4]) == "RIFF" {
		i := bytes.Index(b, []byte("fram"))
		if i < 0 {
			return nil, errCursor
		}
		j := bytes.Index(b[i:], []byte("icon"))
		if j < 0 || i+j+8 > len(b) {
			return nil, errCursor
		}
		b = b[i+j+8:]
	}
	if len(b) < 22 {
		return nil, errCursor
	}
	le := binary.LittleEndian
	var best []byte
	bw := 0
	for i := 0; i < int(le.Uint16(b[4:])) && 22+16*i <= len(b); i++ {
		e := b[6+16*i:]
		w, n, off := int(e[0]), int(le.Uint32(e[8:])), int(le.Uint32(e[12:]))
		if w == 0 {
			w = 256
		}
		if n > 0 && off > 0 && off < len(b) && n <= len(b)-off && w > bw && w <= 128 || best == nil && n > 0 && off > 0 && off < len(b) && n <= len(b)-off {
			best, bw = b[off:off+n], w
		}
	}
	if len(best) < 40 {
		return nil, errCursor
	}
	if string(best[:4]) == "\x89PNG" {
		c, err := png.DecodeConfig(bytes.NewReader(best))
		if err != nil || c.Width > 512 || c.Height > 512 {
			return nil, errCursor
		}
		return png.Decode(bytes.NewReader(best))
	}
	return dibImage(best)
}

func dibImage(d []byte) (image.Image, error) {
	le := binary.LittleEndian
	hs, w, h, bpp := int(le.Uint32(d)), int(int32(le.Uint32(d[4:]))), int(int32(le.Uint32(d[8:])))/2, int(le.Uint16(d[14:]))
	if hs < 40 || hs > len(d) || w < 1 || h < 1 || w > 512 || h > 512 || le.Uint32(d[16:]) != 0 {
		return nil, errCursor
	}
	var pal []byte
	off := hs
	switch bpp {
	case 1, 4, 8:
		n := int(le.Uint32(d[32:]))
		if n == 0 || n > 1<<bpp {
			n = 1 << bpp
		}
		if off+n*4 > len(d) {
			return nil, errCursor
		}
		pal, off = d[off:off+n*4], off+n*4
	case 24, 32:
	default:
		return nil, errCursor
	}
	stride, mstride := (w*bpp+31)/32*4, (w+31)/32*4
	if off+stride*h > len(d) {
		return nil, errCursor
	}
	pix, mask := d[off:off+stride*h], d[off+stride*h:]
	hasMask := len(mask) >= mstride*h
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	alpha := false
	for y := 0; y < h; y++ {
		row := pix[(h-1-y)*stride:]
		for x := 0; x < w; x++ {
			var c color.NRGBA
			switch bpp {
			case 32:
				c = color.NRGBA{row[x*4+2], row[x*4+1], row[x*4], row[x*4+3]}
				alpha = alpha || c.A != 0
			case 24:
				c = color.NRGBA{row[x*3+2], row[x*3+1], row[x*3], 255}
			default:
				i := int(row[x*bpp/8]>>(8-bpp-x*bpp%8)) & (1<<bpp - 1)
				if i*4+3 < len(pal) {
					c = color.NRGBA{pal[i*4+2], pal[i*4+1], pal[i*4], 255}
				}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	if !alpha && hasMask { // older pictures keep transparency in a separate mask
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				a := uint8(255)
				if mask[(h-1-y)*mstride+x/8]>>(7-x%8)&1 == 1 {
					a = 0
				}
				img.Pix[y*img.Stride+x*4+3] = a
			}
		}
	}
	return img, nil
}
