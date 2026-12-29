package main

import (
	"image"
	"image/draw"
	_ "image/png"
	"io/fs"
	"math"
	"math/rand/v2"
)

// Sprite is premultiplied BGRA, the format Windows layered windows expect.
type Sprite struct {
	w, h int
	pix  []byte
}

type Rect struct{ X0, Y0, X1, Y1 int }

func (r Rect) W() int      { return r.X1 - r.X0 }
func (r Rect) H() int      { return r.Y1 - r.Y0 }
func (r Rect) Empty() bool { return r.X1 <= r.X0 || r.Y1 <= r.Y0 }
func (r Rect) union(o Rect) Rect {
	if r.Empty() {
		return o
	}
	return Rect{min(r.X0, o.X0), min(r.Y0, o.Y0), max(r.X1, o.X1), max(r.Y1, o.Y1)}
}

func spriteFrom(img image.Image) *Sprite {
	b := img.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(rgba, rgba.Bounds(), img, b.Min, draw.Src)
	s := &Sprite{b.Dx(), b.Dy(), rgba.Pix}
	s.swap()
	return s
}

func (s *Sprite) swap() { // RGBA <-> BGRA
	for i := 0; i < len(s.pix); i += 4 {
		s.pix[i], s.pix[i+2] = s.pix[i+2], s.pix[i]
	}
}

func (s *Sprite) image() image.Image {
	c := &Sprite{s.w, s.h, append([]byte(nil), s.pix...)}
	c.swap()
	return &image.RGBA{Pix: c.pix, Stride: c.w * 4, Rect: image.Rect(0, 0, c.w, c.h)}
}

func loadSprite(fsys fs.FS, name string, percent int) (*Sprite, error) {
	f, err := fsys.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, err
	}
	s := spriteFrom(img)
	if percent != 100 {
		s = s.scale(max(1, s.w*percent/100), max(1, s.h*percent/100))
	}
	return s, nil
}

// scale resamples one axis at a time with a triangle filter. Working on
// premultiplied pixels keeps the edges free of dark fringes.
func (s *Sprite) scale(nw, nh int) *Sprite {
	axis := func(src []byte, n, m, lines, step, line int) []byte { // n -> m samples per line
		out := make([]byte, m*lines*4)
		ratio := float64(n) / float64(m)
		rad := max(1, ratio)
		for i := 0; i < m; i++ {
			c := (float64(i)+.5)*ratio - .5
			lo, hi := int(math.Ceil(c-rad)), int(math.Floor(c+rad))
			for l := 0; l < lines; l++ {
				var sum [4]float64
				var tot float64
				for k := lo; k <= hi; k++ {
					w := 1 - math.Abs(float64(k)-c)/rad
					if w <= 0 {
						continue
					}
					tot += w
					p := clamp(k, 0, n-1)*step + l*line
					for ch := 0; ch < 4; ch++ {
						sum[ch] += w * float64(src[p+ch])
					}
				}
				q := 0
				if step == 4 { // horizontal
					q = (l*m + i) * 4
				} else {
					q = (i*lines + l) * 4
				}
				for ch := 0; ch < 4; ch++ {
					out[q+ch] = byte(sum[ch]/tot + .5)
				}
			}
		}
		return out
	}
	p := axis(s.pix, s.w, nw, s.h, 4, s.w*4)
	p = axis(p, s.h, nh, nw, nw*4, 4)
	return &Sprite{nw, nh, p}
}

type particle struct {
	anim   *Anim
	x, y   float64
	vx, vy float64 // pixels per frame
	born   int64
	trail  bool
}

const stillMs = 480 // how long a single picture stays before it has faded

// at returns the frame to show now, its corner, and its opacity (0-256).
func (p *particle) at(now int64) (s *Sprite, x, y, alpha int) {
	age := float64(now - p.born)
	t := max(0, age/p.anim.ms)
	i, alpha := int(t), 256
	if len(p.anim.frames) == 1 {
		if age >= stillMs {
			return nil, 0, 0, 0
		}
		i, alpha = 0, min(256, int((stillMs-age)*2*256/stillMs))
	}
	if i >= len(p.anim.frames) {
		return nil, 0, 0, 0
	}
	s = p.anim.frames[i]
	return s, int(math.Round(p.x+p.vx*t)) - s.w/2, int(math.Round(p.y+p.vy*t)) - s.h/2, alpha
}

const (
	maxTrail   = 45
	maxClicks  = 12
	slideMs    = 1300 // how long each floating word stays
	followIdle = 2500 // it hides this long after the mouse stops
)

// Input is what the platform layer sees on each tick.
type Input struct {
	Now    int64 // ms
	X, Y   int
	Arrow  bool    // the normal pointer is showing
	Hidden bool    // fullscreen, or effects switched off
	Screen Rect    // monitor under the pointer
	Scale  float64 // pointer size, 1 = the usual 32 pixels
}

type Engine struct {
	cfg              Config
	fx               *FX
	parts            []particle
	started          bool
	lastX, lastY     int
	lastMove         int64
	acc              float64
	n                int
	face             float64 // 0..1 opacity
	faceAt           int64
	faceX, faceY     int
	word             float64 // 0..1 opacity of the floating word
	wordX, wordY     float64
	wordAt, wordOn   int64 // time moving, and when the current word began
	wordN            int
	prevNow          int64
	sleeping, hidden bool
	fellAsleep       bool // set for one tick, so its sound plays once
}

func newEngine(c Config, fx *FX) *Engine { return &Engine{cfg: c, fx: fx} }

func (e *Engine) set(c Config, fx *FX) {
	e.cfg, e.fx = c, fx
	e.parts, e.face, e.word, e.wordN, e.sleeping = nil, 0, 0, 0, false
}

func rnd(lo, hi float64) float64 { return lo + rand.Float64()*(hi-lo) }

func (e *Engine) Tick(in Input) {
	if in.Scale < 1 {
		in.Scale = 1
	}
	dt := in.Now - e.prevNow
	e.prevNow = in.Now
	e.fellAsleep = false
	if !e.started {
		e.started = true
		e.lastX, e.lastY, e.lastMove, dt = in.X, in.Y, in.Now, 0
	}
	live := e.parts[:0]
	for _, p := range e.parts {
		if s, _, _, _ := p.at(in.Now); s != nil {
			live = append(live, p)
		}
	}
	e.parts = live

	dx, dy := float64(in.X-e.lastX), float64(in.Y-e.lastY)
	dist := math.Hypot(dx, dy)
	if dist >= 1 {
		e.lastX, e.lastY, e.lastMove = in.X, in.Y, in.Now
	}
	e.hidden = in.Hidden
	if in.Hidden {
		e.parts, e.acc, e.face, e.word, e.sleeping = nil, 0, 0, 0, false
		e.lastMove = in.Now // the nap countdown restarts when the game closes
		return
	}
	if dist >= 1 {
		e.spawnTrail(in, dist)
	}
	e.tickWord(in, dt)
	e.tickFace(in, dt)
}

func (e *Engine) spawnTrail(in Input, dist float64) {
	kinds := e.fx.Trail
	if !e.cfg.Trail || len(kinds) == 0 || dist > 400 || e.cfg.OnlyArrow && !in.Arrow {
		e.acc = 0
		return
	}
	e.acc += dist
	count := 0
	for _, p := range e.parts {
		if p.trail {
			count++
		}
	}
	for i := 0; i < 3 && e.acc >= float64(e.cfg.Spacing) && count < maxTrail; i++ {
		e.acc -= float64(e.cfg.Spacing)
		count++
		kind := kinds[e.n%len(kinds)]
		e.n++
		vy := kind.lift * rnd(1, 2)
		e.parts = append(e.parts, particle{anim: kind, born: in.Now, trail: true,
			x: float64(in.X) + 8*in.Scale + rnd(-5, 5), y: float64(in.Y) + 12*in.Scale + rnd(-5, 5), vx: rnd(-.8, .8), vy: vy})
	}
	// Never let unspent distance pile up into a late burst.
	e.acc = min(e.acc, float64(e.cfg.Spacing))
}

// tickWord moves the pack's word softly after the pointer while it moves.
func (e *Engine) tickWord(in Input, dt int64) {
	if len(e.fx.Follow) == 0 || !e.cfg.Follow {
		e.word = 0
		return
	}
	tx, ty := float64(in.X)+40*in.Scale, float64(in.Y)+30*in.Scale
	idle := in.Now - e.lastMove
	if e.word == 0 || math.Hypot(tx-e.wordX, ty-e.wordY) > 600 {
		e.wordX, e.wordY = tx, ty
	}
	k := 1 - math.Pow(.8, float64(dt)/30)
	e.wordX += (tx - e.wordX) * k
	e.wordY += (ty - e.wordY) * k
	if idle < 250 {
		if e.wordAt += dt; e.wordAt >= slideMs {
			e.wordAt = 0
			e.wordN = (e.wordN + 1) % len(e.fx.Follow)
			e.wordOn = in.Now
		}
	}
	if idle < followIdle && !e.sleeping {
		e.word = min(1, e.word+float64(dt)/200)
	} else {
		e.word = max(0, e.word-float64(dt)/200)
	}
}

func (e *Engine) tickFace(in Input, dt int64) {
	nap := e.fx.Click["sleep"]
	want := nap != nil && e.cfg.Sleep && in.Now-e.lastMove >= int64(e.cfg.SleepAfter)*1000
	if want && !e.sleeping {
		e.faceAt = in.Now
		e.fellAsleep = true
		s := nap.frames[0]
		// Sit beside the pointer, but never off the edge of the screen.
		x, y := in.X+int(40*in.Scale)-s.w/2, in.Y+int(30*in.Scale)-s.h/2
		if !in.Screen.Empty() {
			if x+s.w > in.Screen.X1 {
				x = in.X - 40 - s.w/2
			}
			if y+s.h > in.Screen.Y1 {
				y = in.Y - 30 - s.h/2
			}
			x = clamp(x, in.Screen.X0, in.Screen.X1-s.w)
			y = clamp(y, in.Screen.Y0, in.Screen.Y1-s.h)
		}
		e.faceX, e.faceY = x, y
	}
	e.sleeping = want
	if want {
		e.face = min(1, e.face+float64(dt)/600)
	} else {
		e.face = max(0, e.face-float64(dt)/150)
	}
}

// Click reports whether the click counts, so its sound can play too.
func (e *Engine) Click(button string, x, y int, now int64) bool {
	if e.hidden || !e.cfg.Enabled {
		return false
	}
	e.lastMove = now // a click also wakes the face
	a := e.fx.Click[button]
	n := 0
	for _, p := range e.parts {
		if !p.trail {
			n++
		}
	}
	if a != nil && n < maxClicks {
		e.parts = append(e.parts, particle{anim: a, x: float64(x), y: float64(y), born: now})
	}
	return true
}

// NextTick tells the platform how soon to call again; 0 means sleep until the
// mouse moves, so an idle computer costs nothing.
func (e *Engine) NextTick(now int64) int {
	switch {
	case len(e.parts) > 0:
		if b := e.Bounds(now); b.W()*b.H() > 1_500_000 {
			return 33
		}
		return 15
	case e.hidden:
		return 500
	case e.word > 0:
		return 15
	case e.sleeping || e.face > 0:
		return 30
	case now-e.lastMove < 300:
		return 15
	case e.cfg.Sleep && e.fx.Click["sleep"] != nil:
		return clamp(int(int64(e.cfg.SleepAfter)*1000-(now-e.lastMove)), 15, 500)
	}
	return 0
}

func loopFrame(a *Anim, since int64) *Sprite {
	return a.frames[int(float64(max(0, since))/a.ms)%len(a.frames)]
}

// overlays lists everything visible now, in drawing order.
func (e *Engine) overlays(now int64, f func(s *Sprite, x, y, alpha int)) {
	for i := range e.parts {
		if s, x, y, a := e.parts[i].at(now); s != nil {
			f(s, x, y, a)
		}
	}
	if e.word > 0 && len(e.fx.Follow) > 0 {
		s := loopFrame(e.fx.Follow[e.wordN%len(e.fx.Follow)], now-e.wordOn)
		f(s, int(math.Round(e.wordX))-s.w/2, int(math.Round(e.wordY))-s.h/2, int(e.word*256))
	}
	if a := e.fx.Click["sleep"]; e.face > 0 && a != nil {
		f(loopFrame(a, now-e.faceAt), e.faceX, e.faceY, int(e.face*256))
	}
}

func (e *Engine) Bounds(now int64) Rect {
	var r Rect
	e.overlays(now, func(s *Sprite, x, y, _ int) { r = r.union(Rect{x, y, x + s.w, y + s.h}) })
	return r
}

// Render draws everything into dst (premultiplied BGRA, stride bytes per row),
// whose top-left pixel is the top-left corner of b.
func (e *Engine) Render(now int64, dst []byte, stride int, b Rect) {
	for y := 0; y < b.H(); y++ {
		clear(dst[y*stride : y*stride+b.W()*4])
	}
	e.overlays(now, func(s *Sprite, x, y, alpha int) { blend(dst, stride, b, s, x, y, alpha) })
}

func blend(dst []byte, stride int, b Rect, s *Sprite, x, y, alpha int) {
	x0, x1 := max(x, b.X0), min(x+s.w, b.X1)
	y0, y1 := max(y, b.Y0), min(y+s.h, b.Y1)
	if x1 <= x0 {
		return
	}
	for py := y0; py < y1; py++ {
		src := s.pix[((py-y)*s.w+x0-x)*4 : ((py-y)*s.w+x1-x)*4]
		d := dst[(py-b.Y0)*stride+(x0-b.X0)*4:]
		d = d[:len(src)]
		for i := 0; i < len(src); i += 4 {
			a := int(src[i+3])
			if a == 0 {
				continue
			}
			inv := 255 - a*alpha>>8
			for c := i; c < i+4; c++ {
				d[c] = byte(min(255, int(src[c])*alpha>>8+(int(d[c])*inv+127)/255))
			}
		}
	}
}
