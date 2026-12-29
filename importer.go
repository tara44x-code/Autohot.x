package main

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/gif"
	"image/png"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	_ "image/jpeg"
)

// Limits keep a broken or hostile zip from filling memory or disk.
const (
	maxZip     = 80 << 20
	maxEntries = 4000
	maxFile    = 25 << 20
	maxTotal   = 200 << 20
	maxFrames  = 120
	maxSide    = 256
	maxSeqs    = 40
	maxSounds  = 30
	maxPacks   = 12
)

type zfile struct {
	dir, stem, ext string
	data           []byte
}

func (f zfile) base() string { return f.stem + f.ext }

var wanted = map[string]bool{".cur": true, ".ani": true, ".inf": true, ".ahk": true, ".png": true, ".gif": true, ".jpg": true, ".jpeg": true,
	".wav": true, ".mp3": true, ".ogg": true, ".m4a": true, ".aac": true, ".flac": true, ".opus": true, ".zip": true}
var audioExt = map[string]bool{".wav": true, ".mp3": true, ".ogg": true, ".m4a": true, ".aac": true, ".flac": true, ".opus": true}

type reader struct {
	files   []zfile
	total   int
	entries int
	skipped map[string]bool
}

func (z *reader) read(b []byte, prefix string, depth int) error {
	r, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return errors.New("هذا مو ملف ZIP صحيح. إذا هو RAR أو 7Z، فكه واضغطه ZIP")
	}
	for _, e := range r.File {
		if z.entries++; z.entries > maxEntries {
			return errors.New("الملف بيه عدد كبير هواية من الملفات")
		}
		name := strings.ReplaceAll(e.Name, `\`, "/")
		if strings.HasSuffix(name, "/") || strings.Contains(name, "__MACOSX") || strings.HasPrefix(path.Base(name), "._") {
			continue
		}
		ext := strings.ToLower(path.Ext(name))
		if !wanted[ext] {
			z.skipped[ext] = true
			continue
		}
		if e.Flags&1 != 0 {
			return errors.New("الملف عليه كلمة سر. فكه واضغطه من جديد بدون كلمة سر")
		}
		f, err := e.Open()
		if err != nil {
			return errors.New("الملف تالف: " + path.Base(name))
		}
		d, err := io.ReadAll(io.LimitReader(f, maxFile+1))
		f.Close()
		if err != nil {
			return errors.New("الملف تالف: " + path.Base(name))
		}
		if z.total += len(d); len(d) > maxFile || z.total > maxTotal {
			return errors.New("محتوى الملف كبير أكثر من اللازم")
		}
		base := path.Base(name)
		stem := base[:len(base)-len(ext)]
		dir := path.Join(prefix, path.Dir(name))
		if ext == ".zip" {
			if depth < 1 {
				_ = z.read(d, path.Join(dir, stem), depth+1) // a broken inner zip is just ignored
			}
			continue
		}
		z.files = append(z.files, zfile{dir, stem, ext, d})
	}
	return nil
}

func newID() string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func within(dir, root string) bool {
	return root == "." || dir == root || strings.HasPrefix(dir, root+"/")
}

// importZip reads the zip in memory and writes only files it made itself,
// under names it chose. Scripts are read as text for hints and never run.
func (l library) importZip(b []byte, title string) ([]*Pack, error) {
	z := &reader{skipped: map[string]bool{}}
	if err := z.read(b, "", 0); err != nil {
		return nil, err
	}
	var dirs []string
	for _, f := range z.files {
		if isCursor(f) && !slices.Contains(dirs, f.dir) {
			dirs = append(dirs, f.dir)
		}
	}
	sort.Strings(dirs)
	if len(dirs) > maxPacks {
		dirs = dirs[:maxPacks]
	}
	groups := map[string][]zfile{}
	if len(dirs) == 0 {
		dirs = []string{"."}
	}
	for _, f := range z.files {
		if isCursor(f) {
			groups[f.dir] = append(groups[f.dir], f)
			continue
		}
		// Effects belong to the closest cursor folder above them, else to every set.
		best := ""
		for _, d := range dirs {
			if within(f.dir, d) && len(d) > len(best) {
				best = d
			}
		}
		if best != "" {
			groups[best] = append(groups[best], f)
		} else {
			for _, d := range dirs {
				groups[d] = append(groups[d], f)
			}
		}
	}
	title = strings.TrimSpace(title)
	if title == "" {
		title = "بكج جديد"
	}
	var out []*Pack
	for _, d := range dirs {
		name := title
		if len(dirs) > 1 {
			name = title + " - " + path.Base(d)
		}
		p, err := l.build(groups[d], cleanName(name), z.skipped)
		if err != nil {
			for _, q := range out {
				_ = l.remove(q.ID)
			}
			return nil, err
		}
		if p != nil {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("ما لكيت داخل الملف مؤشرات (cur أو ani) ولا صور ولا أصوات")
	}
	return out, nil
}

func cleanName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 || r == utf8.RuneError || r >= 0x202A && r <= 0x202E || r >= 0x2066 && r <= 0x2069 {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > 60 {
		s = string(r[:60])
	}
	return strings.TrimSpace(s)
}

func isCursor(f zfile) bool {
	switch f.ext {
	case ".ani":
		return len(f.data) > 12 && string(f.data[:4]) == "RIFF" && string(f.data[8:12]) == "ACON"
	case ".cur":
		return len(f.data) > 22 && string(f.data[:4]) == "\x00\x00\x02\x00"
	}
	return false
}

func (l library) build(files []zfile, name string, skipped map[string]bool) (*Pack, error) {
	p := &Pack{ID: newID(), Name: name, Cursors: map[string]string{}, Click: map[string]string{}, Audio: map[string]string{}}
	tmp := filepath.Join(l.dir, "tmp-"+p.ID)
	defer os.RemoveAll(tmp)
	put := func(rel string, b []byte) error {
		dst := filepath.Join(tmp, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return err
		}
		return os.WriteFile(dst, b, 0o600)
	}
	var script string
	for _, f := range files {
		if f.ext == ".ahk" {
			script += decodeText(f.data) + "\n"
		}
	}

	// Pointers
	roles := cursorsByRole(files)
	for _, r := range cursorRoles {
		f, ok := roles[r.reg]
		if !ok {
			continue
		}
		file := strings.ToLower(r.reg) + f.ext
		if err := put("cur/"+file, f.data); err != nil {
			return nil, err
		}
		p.Cursors[r.reg] = file
		if img, err := cursorImage(f.data); err == nil {
			if err := put("shot/"+r.reg+".png", encodePNG(img)); err != nil {
				return nil, err
			}
			p.Shots = append(p.Shots, r.reg)
		}
	}

	// Pictures and animations
	seqs, stems := collectSeqs(files)
	for i, s := range seqs {
		id := fmt.Sprintf("s%d", i+1)
		for k, img := range s.frames {
			if err := put(fmt.Sprintf("fx/%s/%02d.png", id, k+1), encodePNG(img)); err != nil {
				return nil, err
			}
		}
		p.Seqs = append(p.Seqs, Seq{ID: id, Name: cleanName(s.name), N: len(s.frames), Ms: s.ms})
	}
	// Sounds are converted later by the settings page, which can decode every format.
	var snd []string
	for _, f := range files {
		if audioExt[f.ext] && len(p.Sounds) < maxSounds {
			id := fmt.Sprintf("a%d", len(p.Sounds)+1)
			if err := put("snd/"+id+".src", f.data); err != nil {
				return nil, err
			}
			p.Sounds = append(p.Sounds, Sound{ID: id, Name: cleanName(f.stem), File: id + ".src"})
			snd = append(snd, f.base())
		}
	}
	if len(p.Cursors) == 0 && len(p.Seqs) == 0 && len(p.Sounds) == 0 {
		return nil, nil
	}
	assign(p, stems, snd, script)

	// Tell the person what is missing, in plain words.
	if n := len(p.Cursors); n > 0 && n < len(cursorRoles) {
		var miss []string
		for _, r := range cursorRoles {
			if p.Cursors[r.reg] == "" {
				miss = append(miss, r.ar)
			}
		}
		p.Notes = append(p.Notes, "مؤشرات ناقصة تبقى مال وندوز: "+strings.Join(miss, "، "))
	}
	if len(p.Cursors) == 0 {
		p.Notes = append(p.Notes, "ما بيه مؤشرات، بس مؤثرات")
	}
	if skipped[".webp"] {
		p.Notes = append(p.Notes, "صور webp ما تنقرا. حولها PNG أو GIF")
	}
	if skipped[".exe"] {
		p.Notes = append(p.Notes, "بيه ملف exe. البرنامج ما يشغله حتى تبقى حاسبتك بأمان")
	}
	p.tidy()
	if err := writeJSON(filepath.Join(tmp, "pack.json"), p); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, l.path(p.ID)); err != nil {
		return nil, err
	}
	return p, nil
}

func decodeText(b []byte) string {
	if len(b) >= 2 && b[0] == 0xFF && b[1] == 0xFE {
		u := make([]uint16, (len(b)-2)/2)
		for i := range u {
			u[i] = binary.LittleEndian.Uint16(b[2+2*i:])
		}
		return string(utf16.Decode(u))
	}
	return strings.TrimPrefix(string(b), "\uFEFF")
}

// ---------- Which pointer is which ----------

func cursorsByRole(files []zfile) map[string]zfile {
	byName := map[string]zfile{}
	var cur []zfile
	for _, f := range files {
		if isCursor(f) {
			byName[strings.ToLower(f.base())] = f
			cur = append(cur, f)
		}
	}
	out := map[string]zfile{}
	for _, f := range files { // an install file is the most reliable source
		if f.ext == ".inf" {
			for role, name := range parseINF(decodeText(f.data)) {
				if c, ok := byName[strings.ToLower(name)]; ok {
					out[role] = c
				}
			}
		}
	}
	used := map[string]bool{}
	for _, f := range out {
		used[strings.ToLower(f.base())] = true
	}
	sort.Slice(cur, func(i, j int) bool { return cur[i].base() < cur[j].base() })
	for _, f := range cur {
		if used[strings.ToLower(f.base())] {
			continue
		}
		if r := roleFromName(f.stem); r != "" {
			if _, ok := out[r]; !ok {
				out[r] = f
			}
		}
	}
	if _, ok := out["Arrow"]; !ok && len(cur) == 1 && len(out) == 0 {
		out["Arrow"] = cur[0] // a single file can only be the main pointer
	}
	return out
}

var notWord = regexp.MustCompile(`[^\p{L}\p{N}]+`)

// First match wins, so specific names come before general ones.
var roleWords = []struct {
	role  string
	words []string
}{
	{"SizeNWSE", []string{"dgn1", "nwse", "diagonal1", "diagonalresize1", "diag1", "diagonal01"}},
	{"SizeNESW", []string{"dgn2", "nesw", "diagonal2", "diagonalresize2", "diag2", "diagonal02"}},
	{"SizeNS", []string{"vert", "sizens", "northsouth", "resizev", "عمودي"}},
	{"SizeWE", []string{"horz", "horiz", "sizewe", "sizeew", "westeast", "resizeh", "افقي"}},
	{"AppStarting", []string{"working", "appstarting", "background", "بالخلفية"}},
	{"Wait", []string{"busy", "wait", "loading", "مشغول", "تحميل"}},
	{"Help", []string{"help", "question", "مساعدة"}},
	{"NWPen", []string{"handwriting", "nwpen", "pen", "pencil", "قلم"}},
	{"No", []string{"unavail", "forbidden", "notallowed", "denied", "blocked", "ممنوع"}},
	{"Crosshair", []string{"precision", "cross", "دقة"}},
	{"IBeam", []string{"text", "ibeam", "beam", "نص"}},
	{"UpArrow", []string{"alternate", "alternative", "uparrow", "بديل"}},
	{"SizeAll", []string{"move", "sizeall", "تحريك"}},
	{"Hand", []string{"link", "hand", "رابط"}},
	{"Pin", []string{"pin", "location", "موقع"}},
	{"Person", []string{"person", "شخص"}},
	{"Arrow", []string{"normal", "arrow", "pointer", "default", "main", "cursor", "عادي", "رئيسي"}},
}

func roleFromName(stem string) string {
	s := strings.ToLower(notWord.ReplaceAllString(stem, ""))
	switch s {
	case "no":
		return "No"
	case "up":
		return "UpArrow"
	case "ns":
		return "SizeNS"
	case "we", "ew":
		return "SizeWE"
	}
	for _, r := range roleWords {
		for _, w := range r.words {
			if strings.Contains(s, w) {
				return r.role
			}
		}
	}
	return ""
}

func splitINF(s string) []string {
	var out []string
	var b strings.Builder
	q := false
	for _, r := range s {
		switch {
		case r == '"':
			q = !q
		case r == ',' && !q:
			out = append(out, strings.TrimSpace(b.String()))
			b.Reset()
		default:
			b.WriteRune(r)
		}
	}
	return append(out, strings.TrimSpace(b.String()))
}

var infVar = regexp.MustCompile(`%([^%\\,]+)%`)

func parseINF(text string) map[string]string {
	vars := map[string]string{}
	section := ""
	var lines []string
	for _, ln := range strings.Split(text, "\n") {
		ln = strings.TrimSpace(ln)
		if strings.HasPrefix(ln, ";") || ln == "" {
			continue
		}
		if strings.HasPrefix(ln, "[") {
			section = strings.ToLower(strings.Trim(ln, "[] "))
			continue
		}
		if section == "strings" {
			if k, v, ok := strings.Cut(ln, "="); ok {
				vars[strings.ToLower(strings.TrimSpace(k))] = strings.Trim(strings.TrimSpace(v), `"`)
			}
			continue
		}
		lines = append(lines, ln)
	}
	base := func(s string) string {
		s = strings.TrimSpace(s)
		return s[strings.LastIndexAny(s, `\/`)+1:]
	}
	out := map[string]string{}
	set := func(role, v string) {
		if v = base(v); v != "" {
			if _, ok := out[role]; !ok {
				out[role] = v
			}
		}
	}
	for _, ln := range lines {
		ln = infVar.ReplaceAllStringFunc(ln, func(m string) string {
			if v, ok := vars[strings.ToLower(m[1:len(m)-1])]; ok {
				return v
			}
			return m
		})
		f := splitINF(ln)
		if len(f) < 5 || !strings.EqualFold(f[0], "HKCU") {
			continue
		}
		switch strings.ToLower(strings.Trim(f[1], `\`)) {
		case strings.ToLower(schemesKey):
			for i, v := range strings.Split(strings.Join(f[4:], ","), ",") {
				if i < len(cursorRoles) {
					set(cursorRoles[i].reg, v)
				}
			}
		case strings.ToLower(cursorKey):
			for _, r := range cursorRoles {
				if strings.EqualFold(f[2], r.reg) {
					set(r.reg, f[4])
				}
			}
		}
	}
	return out
}

// ---------- Pictures ----------

type rawSeq struct {
	name   string
	ms     int
	frames []image.Image
}

var numbered = regexp.MustCompile(`^(.*?)[ _\-.(]*(\d+)\)?$`)
var decorative = regexp.MustCompile(`(?i)preview|screenshot|thumb|readme|cover|banner|logo|sample|معاينة`)

func collectSeqs(files []zfile) (out []rawSeq, stems []string) {
	type item struct {
		n int
		f zfile
	}
	groups := map[string][]item{}
	names := map[string]string{}
	var order []string
	for _, f := range files {
		if f.ext != ".png" && f.ext != ".gif" && f.ext != ".jpg" && f.ext != ".jpeg" || decorative.MatchString(f.stem) {
			continue
		}
		key, name, n := f.dir+"/"+f.base(), f.stem, 0
		if m := numbered.FindStringSubmatch(f.stem); m != nil && f.ext != ".gif" {
			if n2, err := strconv.Atoi(m[2]); err == nil {
				n, name = n2, m[1]
				if name == "" {
					name = path.Base(f.dir)
				}
				key = f.dir + "/" + m[1] + "#"
			}
		}
		if _, ok := groups[key]; !ok {
			order = append(order, key)
			names[key] = name
		}
		groups[key] = append(groups[key], item{n, f})
	}
	sort.Strings(order)
	for _, key := range order {
		if len(out) == maxSeqs {
			break
		}
		g := groups[key]
		sort.SliceStable(g, func(i, j int) bool { return g[i].n < g[j].n })
		s := rawSeq{name: names[key]}
		for _, it := range g {
			if len(s.frames) >= maxFrames {
				break
			}
			if it.f.ext == ".gif" {
				s.frames, s.ms = gifFrames(it.f.data)
				break
			}
			if img := decodeImage(it.f.data); img != nil {
				s.frames = append(s.frames, img)
			}
		}
		if len(s.frames) > 0 {
			out = append(out, s)
			stems = append(stems, names[key])
		}
	}
	return
}

func decodeImage(b []byte) image.Image {
	c, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || c.Width < 1 || c.Height < 1 || c.Width > 2048 || c.Height > 2048 {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil
	}
	return shrink(img)
}

func gifFrames(b []byte) ([]image.Image, int) {
	c, err := gif.DecodeConfig(bytes.NewReader(b))
	if err != nil || c.Width < 1 || c.Height < 1 || c.Width > 1024 || c.Height > 1024 {
		return nil, 0
	}
	g, err := gif.DecodeAll(bytes.NewReader(b))
	if err != nil || len(g.Image) == 0 {
		return nil, 0
	}
	step := (len(g.Image) + maxFrames - 1) / maxFrames
	canvas := image.NewRGBA(image.Rect(0, 0, c.Width, c.Height))
	var out []image.Image
	total := 0
	for i, fr := range g.Image {
		total += g.Delay[i] * 10
		var prev *image.RGBA
		if g.Disposal[i] == gif.DisposalPrevious {
			prev = image.NewRGBA(canvas.Rect)
			copy(prev.Pix, canvas.Pix)
		}
		draw.Draw(canvas, fr.Bounds(), fr, fr.Bounds().Min, draw.Over)
		if i%step == 0 {
			cp := image.NewRGBA(canvas.Rect)
			copy(cp.Pix, canvas.Pix)
			out = append(out, shrink(cp))
		}
		switch g.Disposal[i] {
		case gif.DisposalBackground:
			draw.Draw(canvas, fr.Bounds(), image.Transparent, image.Point{}, draw.Src)
		case gif.DisposalPrevious:
			canvas = prev
		}
	}
	return out, clamp(total/len(out), 15, 200)
}

func shrink(img image.Image) image.Image {
	s := spriteFrom(img)
	if m := max(s.w, s.h); m > maxSide {
		s = s.scale(max(1, s.w*maxSide/m), max(1, s.h*maxSide/m))
	}
	return s.image()
}

func encodePNG(img image.Image) []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// ---------- Which effect does what ----------

var jobWords = []struct {
	job   string
	words []string
}{
	{"trail", []string{"trail", "particle", "اثر", "أثر", "ذيل"}},
	{"sleep", []string{"sleep", "idle", "snore", "sad", "zzz", "نوم", "نعسان", "شخير"}},
	{"right", []string{"right", "rclick", "rbutton", "يمين"}},
	{"middle", []string{"middle", "mclick", "mbutton", "wheel", "وسط"}},
	{"left", []string{"left", "lclick", "lbutton", "يسار"}},
	{"click", []string{"click", "tap", "press", "نقر", "كليك"}},
	{"follow", []string{"name", "word", "slide", "follow", "اسم"}},
}

func jobFromName(s string) string {
	s = strings.ToLower(s)
	for _, j := range jobWords {
		for _, w := range j.words {
			if strings.Contains(s, w) {
				return j.job
			}
		}
	}
	return ""
}

var (
	reSeq   = regexp.MustCompile(`(?im)^\s*(\w+)\s*:=\s*Seq\(\s*"([^"]+)"`)
	reHot   = regexp.MustCompile(`(?im)^\s*[~*$]*([LRM])Button\s*::`)
	reCall  = regexp.MustCompile(`(?i)\(\s*(\w+)\s*,\s*(\d+)`)
	reSlide = regexp.MustCompile(`(?im)^\s*SLIDES\s*:=\s*\[(.*)\]`)
	reQuote = regexp.MustCompile(`"([^"]+)"`)
	reIdle  = regexp.MustCompile(`(?im)^\s*SADF\s*:=\s*Seq\(\s*"([^"]+)"`)
	reTrail = regexp.MustCompile(`(?ims)^\s*Trail\(\)\s*\{(.*?)^\}`)
	reSized = regexp.MustCompile(`(?im)Seq\(\s*"([^"]+)"\s*,\s*\d+\s*,\s*(\w+)`)
	reNum   = regexp.MustCompile(`^\s*(\d{1,4})\b`)
	reWord  = regexp.MustCompile(`\w+`)
	reNoTxt = regexp.MustCompile(`(?im)^\s*NAME_ON\s*:=\s*(false|0)`)
	reVar   = regexp.MustCompile(`(?im)^\s*(\w+)\s*:=\s*(.*)$`)
)

var buttons = map[string]string{"L": "left", "R": "right", "M": "middle"}

// hotkeyBody returns the text a hotkey runs: one line, or its { } block.
func hotkeyBody(s string) string {
	line, rest, _ := strings.Cut(s, "\n")
	if strings.HasSuffix(strings.TrimSpace(line), "{") || strings.TrimSpace(line) == "" && strings.HasPrefix(strings.TrimSpace(rest), "{") {
		if i := strings.Index(s, "\n}"); i >= 0 {
			return s[:i]
		}
	}
	return line
}

func assign(p *Pack, stems, sounds []string, script string) {
	idx := func(stem string) string {
		for i, s := range stems {
			if strings.EqualFold(s, stem) {
				return p.Seqs[i].ID
			}
		}
		return ""
	}
	used, heard := map[string]bool{}, map[string]bool{}
	soundFor := func(job, id string) {
		if id != "" && p.Audio[job] == "" {
			p.Audio[job] = id
			heard[id] = true
		}
	}
	jobOf := map[string]string{} // seq ID -> job

	if script != "" {
		vars, plain := map[string]string{}, map[string]string{}
		for _, m := range reVar.FindAllStringSubmatch(script, -1) {
			plain[strings.ToLower(m[1])] = strings.ToLower(m[2])
		}
		number := func(name string, lo, hi int) int { // a "NAME := 80" setting, or 0
			if m := reNum.FindStringSubmatch(plain[strings.ToLower(name)]); m != nil {
				if n, _ := strconv.Atoi(m[1]); n >= lo && n <= hi {
					return n
				}
			}
			return 0
		}
		for _, m := range reSized.FindAllStringSubmatch(script, -1) {
			if s := p.seq(idx(m[1])); s != nil && s.Size == 0 {
				s.Size = number(m[2], 20, 300)
			}
		}
		for _, m := range reSeq.FindAllStringSubmatch(script, -1) {
			vars[strings.ToLower(m[1])] = idx(m[2])
		}
		for _, m := range reHot.FindAllStringSubmatchIndex(script, -1) {
			job := buttons[strings.ToUpper(script[m[2]:m[3]])]
			body := hotkeyBody(script[m[1]:])
			for _, c := range reCall.FindAllStringSubmatch(body, -1) {
				if id := vars[strings.ToLower(c[1])]; id != "" && p.Click[job] == "" {
					p.Click[job] = id
					used[id] = true
					jobOf[id] = job
					if ms, _ := strconv.Atoi(c[2]); ms >= 10 && ms <= 500 {
						p.seq(id).Ms = ms
					}
				}
			}
			// A sound is named right there, or through a variable set elsewhere.
			text := strings.ToLower(body)
			for _, w := range reWord.FindAllString(body, -1) {
				text += " " + plain[strings.ToLower(w)]
			}
			for i, s := range sounds {
				if strings.Contains(text, strings.ToLower(s)) {
					soundFor(job, p.Sounds[i].ID)
					break
				}
			}
		}
		if m := reIdle.FindStringSubmatch(script); m != nil {
			if id := idx(m[1]); id != "" {
				p.Click["sleep"], used[id], jobOf[id] = id, true, "sleep"
				if ms := number("IDLE_FRAME_MS", 10, 500); ms > 0 {
					p.seq(id).Ms = ms
				}
			}
		}
		if m := reTrail.FindStringSubmatch(script); m != nil {
			for _, w := range reWord.FindAllString(m[1], -1) {
				if id := vars[strings.ToLower(w)]; id != "" && !slices.Contains(p.Trail, id) {
					p.Trail = append(p.Trail, id)
					used[id] = true
				}
			}
		}
		if m := reSlide.FindStringSubmatch(script); m != nil && !reNoTxt.MatchString(script) {
			for _, q := range reQuote.FindAllStringSubmatch(m[1], -1) {
				if id := idx(q[1]); id != "" {
					p.Follow = append(p.Follow, id)
					used[id] = true
				}
			}
		}
	}

	var rest []string
	for i, s := range p.Seqs {
		if used[s.ID] {
			continue
		}
		switch j := jobFromName(stems[i]); j {
		case "trail":
			p.Trail = append(p.Trail, s.ID)
		case "follow":
			p.Follow = append(p.Follow, s.ID)
		case "left", "right", "middle", "sleep":
			if p.Click[j] == "" {
				p.Click[j] = s.ID
				jobOf[s.ID] = j
			}
		default:
			rest = append(rest, s.ID)
		}
	}
	for _, id := range rest { // no hint at all: fill what is still empty
		done := false
		for _, j := range []string{"left", "right", "middle"} {
			if p.Click[j] == "" {
				p.Click[j], jobOf[id], done = id, j, true
				break
			}
		}
		if !done && script == "" {
			p.Trail = append(p.Trail, id)
		}
	}

	var click []string
	for i, s := range p.Sounds {
		if heard[s.ID] {
			continue
		}
		stem := strings.TrimSuffix(sounds[i], path.Ext(sounds[i]))
		if j := jobOf[idx(stem)]; j != "" { // bonk.mp3 goes with bonk01.png
			soundFor(j, s.ID)
			continue
		}
		switch j := jobFromName(stem); j {
		case "left", "right", "middle", "sleep":
			soundFor(j, s.ID)
		case "click":
			click = append(click, s.ID)
		}
	}
	for _, id := range click { // click.wav serves every button without its own sound
		for _, j := range []string{"left", "right", "middle"} {
			soundFor(j, id)
		}
	}
	for _, s := range p.Sounds {
		if !heard[s.ID] {
			for _, j := range []string{"left", "right", "middle"} {
				if p.Audio[j] == "" {
					soundFor(j, s.ID)
					break
				}
			}
		}
	}
}
