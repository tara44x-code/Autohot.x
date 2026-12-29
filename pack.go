package main

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
)

//go:embed assets/fx
var fxFS embed.FS

const builtinID = "builtin"

// Seq is one animation: numbered PNG frames in <pack>/fx/<ID>/.
type Seq struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	N    int    `json:"n"`
	Ms   int    `json:"ms"` // per frame, 0 = the usual speed for its job
}

type Sound struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	File  string `json:"file"`  // original file, before conversion
	Ready bool   `json:"ready"` // converted to the wav format we play
	Bad   bool   `json:"bad"`
}

type Pack struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Cursors map[string]string `json:"cursors"` // role -> file
	Shots   []string          `json:"shots"`   // roles that have a preview picture
	Seqs    []Seq             `json:"seqs"`
	Sounds  []Sound           `json:"sounds"`
	Trail   []string          `json:"trail"`
	Follow  []string          `json:"follow"`
	Click   map[string]string `json:"click"` // left/right/middle/sleep -> seq ID
	Audio   map[string]string `json:"audio"` // same keys -> sound ID
	Notes   []string          `json:"notes"`
}

var jobs = []string{"left", "right", "middle", "sleep"}

func builtinPack() *Pack {
	return &Pack{ID: builtinID, Name: "مؤثرات Goofy الافتراضية", Cursors: map[string]string{},
		Seqs: []Seq{{"trailstar", "نجوم", 12, 38}, {"trailbanana", "موز", 12, 38}, {"trailduck", "بطات", 12, 38}, {"trailpoof", "غيمات", 12, 38},
			{"bonk", "طاخ!", 16, 32}, {"honk", "بيب بيب!", 16, 32}, {"tada", "تادا!", 16, 35}, {"sleep", "وجه نعسان", 48, 30}},
		Trail:  []string{"trailstar", "trailbanana", "trailduck", "trailpoof"},
		Click:  map[string]string{"left": "bonk", "right": "honk", "middle": "tada", "sleep": "sleep"},
		Sounds: []Sound{}, Audio: map[string]string{}, Shots: []string{}, Follow: []string{}, Notes: []string{}}
}

func (p *Pack) seq(id string) *Seq {
	for i := range p.Seqs {
		if p.Seqs[i].ID == id {
			return &p.Seqs[i]
		}
	}
	return nil
}
func (p *Pack) sound(id string) *Sound {
	for i := range p.Sounds {
		if p.Sounds[i].ID == id {
			return &p.Sounds[i]
		}
	}
	return nil
}

// tidy drops references to things the pack does not have.
func (p *Pack) tidy() {
	keep := func(l []string) []string {
		out := []string{}
		for _, id := range l {
			if p.seq(id) != nil && !slices.Contains(out, id) {
				out = append(out, id)
			}
		}
		return out
	}
	p.Trail, p.Follow = keep(p.Trail), keep(p.Follow)
	click, audio := map[string]string{}, map[string]string{}
	for _, j := range jobs {
		if p.seq(p.Click[j]) != nil {
			click[j] = p.Click[j]
		}
		if p.sound(p.Audio[j]) != nil {
			audio[j] = p.Audio[j]
		}
	}
	p.Click, p.Audio = click, audio
	if p.Cursors == nil {
		p.Cursors = map[string]string{}
	}
	if p.Seqs == nil {
		p.Seqs = []Seq{}
	}
	if p.Sounds == nil {
		p.Sounds = []Sound{}
	}
	if p.Shots == nil {
		p.Shots = []string{}
	}
	if p.Notes == nil {
		p.Notes = []string{}
	}
}

func (p *Pack) hasEffects() bool { return len(p.Seqs) > 0 || len(p.Sounds) > 0 }

// library is the folder of imported packs.
type library struct{ dir string }

var idRe = regexp.MustCompile(`^[0-9a-f]{12}$`)

func (l library) path(id string, more ...string) string {
	return filepath.Join(append([]string{l.dir, id}, more...)...)
}

func (l library) get(id string) (*Pack, error) {
	if id == builtinID {
		p := builtinPack()
		if b, err := os.ReadFile(filepath.Join(l.dir, "builtin.json")); err == nil { // the user's own choices
			var o Pack
			if json.Unmarshal(b, &o) == nil {
				p.Trail, p.Follow, p.Click = o.Trail, o.Follow, o.Click
			}
		}
		p.tidy()
		return p, nil
	}
	if !idRe.MatchString(id) {
		return nil, errors.New("البكج غير موجود")
	}
	b, err := os.ReadFile(l.path(id, "pack.json"))
	if err != nil {
		return nil, errors.New("البكج غير موجود")
	}
	var p Pack
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, errors.New("ملف البكج تالف")
	}
	p.ID = id
	p.tidy()
	return &p, nil
}

func (l library) save(p *Pack) error {
	p.tidy()
	if p.ID == builtinID {
		return writeJSON(filepath.Join(l.dir, "builtin.json"), p)
	}
	return writeJSON(l.path(p.ID, "pack.json"), p)
}

func (l library) list() []*Pack {
	b, _ := l.get(builtinID)
	out := []*Pack{b}
	es, _ := os.ReadDir(l.dir)
	for _, e := range es {
		if e.IsDir() && idRe.MatchString(e.Name()) {
			if p, err := l.get(e.Name()); err == nil {
				out = append(out, p)
			}
		}
	}
	sort.SliceStable(out[1:], func(i, j int) bool { return out[1+i].Name < out[1+j].Name })
	return out
}

func (l library) remove(id string) error {
	if !idRe.MatchString(id) {
		return errors.New("هذا البكج ما ينحذف")
	}
	return os.RemoveAll(l.path(id))
}

func (l library) frames(id string) fs.FS {
	if id == builtinID {
		s, _ := fs.Sub(fxFS, "assets/fx")
		return s
	}
	return os.DirFS(l.path(id, "fx"))
}

// ---------- What the engine plays ----------

type Anim struct {
	frames []*Sprite
	ms     float64
	lift   float64 // vertical drift: +1 falls, 0 stays, -1 floats up
}

type FX struct {
	Trail, Follow []*Anim
	Click         map[string]*Anim  // includes "sleep"
	Audio         map[string][]byte // 16-bit 44.1 kHz stereo samples
}

func liftOf(name string) float64 {
	n := strings.ToLower(name)
	for _, k := range []string{"duck", "bubble", "heart", "balloon", "note", "music", "بط", "قلب", "فقاع"} {
		if strings.Contains(n, k) {
			return -1
		}
	}
	for _, k := range []string{"poof", "cloud", "smoke", "غيم", "دخان"} {
		if strings.Contains(n, k) {
			return 0
		}
	}
	return 1
}

func (l library) load(c Config) (*FX, error) {
	p, err := l.get(c.Effects)
	if err != nil {
		return nil, err
	}
	fsys := l.frames(p.ID)
	anim := func(id string, percent, ms int) (*Anim, error) {
		s := p.seq(id)
		if s == nil {
			return nil, nil
		}
		if s.Ms > 0 {
			ms = s.Ms
		}
		a := &Anim{ms: float64(ms), lift: liftOf(s.Name + " " + s.ID)}
		for i := 1; i <= s.N; i++ {
			sp, err := loadSprite(fsys, fmt.Sprintf("%s/%02d.png", s.ID, i), percent)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", s.Name, err)
			}
			a.frames = append(a.frames, sp)
		}
		return a, nil
	}
	fx := &FX{Click: map[string]*Anim{}, Audio: map[string][]byte{}}
	for _, id := range p.Trail {
		a, err := anim(id, c.TrailSize, 38)
		if err != nil {
			return nil, err
		}
		fx.Trail = append(fx.Trail, a)
	}
	for _, id := range p.Follow {
		a, err := anim(id, 100, 30)
		if err != nil {
			return nil, err
		}
		fx.Follow = append(fx.Follow, a)
	}
	for _, j := range jobs {
		size, ms := c.ClickSize, 32
		if j == "sleep" {
			size, ms = c.SleepSize, 30
		}
		a, err := anim(p.Click[j], size, ms)
		if err != nil {
			return nil, err
		}
		if a != nil {
			fx.Click[j] = a
		}
		if s := p.sound(p.Audio[j]); s != nil && s.Ready && c.Sound && c.Volume > 0 {
			if b, err := os.ReadFile(l.path(p.ID, "snd", s.ID+".wav")); err == nil {
				if pcm, err := wavSamples(b); err == nil {
					fx.Audio[j] = applyVolume(pcm, c.Volume)
				}
			}
		}
	}
	return fx, nil
}

// ---------- Sound data ----------

const maxSoundBytes = 44100 * 4 * 10 // ten seconds

// wavSamples accepts only the one format the settings page produces.
func wavSamples(b []byte) ([]byte, error) {
	if len(b) < 44 || len(b) > maxSoundBytes+44 || string(b[:4]) != "RIFF" ||
		string(b[8:44-8+4]) != "WAVEfmt \x10\x00\x00\x00\x01\x00\x02\x00\x44\xac\x00\x00\x10\xb1\x02\x00\x04\x00\x10\x00data" {
		return nil, errors.New("صيغة الصوت غير صحيحة")
	}
	d := b[44:]
	return d[:len(d)&^3], nil
}

func applyVolume(pcm []byte, percent int) []byte {
	out := make([]byte, len(pcm))
	k := percent * percent * 256 / 10000 // squared, closer to how loudness is heard
	for i := 0; i+1 < len(pcm); i += 2 {
		v := int(int16(uint16(pcm[i])|uint16(pcm[i+1])<<8)) * k >> 8
		out[i], out[i+1] = byte(v), byte(v>>8)
	}
	return out
}
