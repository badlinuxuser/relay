// Package mascot finds, loads and animates the mascot of the side panel.
//
// A mascot is plain files in <home>/mascots/ (Relay writes a few base ones there and picks up
// whatever you add, no restart needed):
//
//	name.txt                 one picture made of text (ASCII art)
//	name.png|jpg|gif         one picture (a GIF plays as an animation)
//	name/                    a folder of frames, played in the order of their names (1.txt, 2.txt, ...;
//	                         natural order: 2 comes before 10). Frames may be text, PNG, JPEG or GIF.
//	name/calm|joy|surprise|noticed|tired     one picture or one folder of frames per mood (the
//	                         file may have an extension: joy.txt, joy.png, joy/). A missing mood
//	                         shows "calm".
//	name/mascot.json         optional: {"name": "My cat", "description": "...", "fps": 4,
//	                         "frame_ms": {"calm/1.txt": 2400, "calm/2.txt": 150}}
//
// The setting mascot_name in settings.json (or the choice on the /settings page) is the name of such
// a file or folder, or a path to one anywhere on the disk. "relay" (or empty) is the built-in pixel
// mascot that follows the colour of the mode.
package mascot

import (
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// DirName is the folder of the mascots inside the Relay folder.
	DirName = "mascots"
	// BuiltinID is the name of the built-in pixel mascot (the default).
	BuiltinID = "relay"

	maxFrames    = 120
	maxTextBytes = 64 << 10
	maxLines     = 40
	maxCols      = 120
	maxSource    = 256 // an image bigger than this (on its longest side) is shrunk when loaded
	minHold      = 40 * time.Millisecond
)

// Moods are the states the mascot shows (see the TUI): calm is the one every mascot must have.
var Moods = []string{"calm", "joy", "surprise", "noticed", "tired"}

func isMood(s string) bool {
	for _, m := range Moods {
		if m == s {
			return true
		}
	}
	return false
}

// Dir is the folder of the mascots.
func Dir(home string) string { return filepath.Join(home, DirName) }

// Pixel is one colour of a picture; A is the opacity (0 = transparent).
type Pixel struct{ R, G, B, A uint8 }

// Pixmap is a picture made of pixels. In the terminal two pixels one above the other are one cell.
type Pixmap struct {
	W, H  int
	Pix   []Pixel
	cache map[[2]int]*Pixmap
}

// Fit returns the picture shrunk (never enlarged) to at most maxCols cells wide and maxRows cells
// high, keeping its proportions; the height is even (two pixels per row). The result is kept, so the
// same size is not computed twice.
func (p *Pixmap) Fit(maxCols, maxRows int) *Pixmap {
	if p == nil || p.W <= 0 || p.H <= 0 || maxCols < 1 || maxRows < 1 {
		return nil
	}
	key := [2]int{maxCols, maxRows}
	if c, ok := p.cache[key]; ok {
		return c
	}
	scale := 1.0
	if s := float64(maxCols) / float64(p.W); s < scale {
		scale = s
	}
	if s := float64(maxRows*2) / float64(p.H); s < scale {
		scale = s
	}
	w := max(1, int(float64(p.W)*scale+0.5))
	h := max(2, int(float64(p.H)*scale+0.5))
	if h%2 == 1 {
		h++
	}
	out := p
	if w != p.W || h != p.H {
		out = resample(p, w, h)
	}
	if p.cache == nil {
		p.cache = map[[2]int]*Pixmap{}
	}
	p.cache[key] = out
	return out
}

// At returns the pixel (x, y); outside the picture it is transparent.
func (p *Pixmap) At(x, y int) Pixel {
	if p == nil || x < 0 || y < 0 || x >= p.W || y >= p.H {
		return Pixel{}
	}
	return p.Pix[y*p.W+x]
}

// resample averages the pixels of src into a w x h picture (opacity-weighted, so the edge of a
// transparent picture does not turn dark).
func resample(src *Pixmap, w, h int) *Pixmap {
	dst := &Pixmap{W: w, H: h, Pix: make([]Pixel, w*h)}
	for y := 0; y < h; y++ {
		y0 := y * src.H / h
		y1 := (y + 1) * src.H / h
		if y1 <= y0 {
			y1 = y0 + 1
		}
		for x := 0; x < w; x++ {
			x0 := x * src.W / w
			x1 := (x + 1) * src.W / w
			if x1 <= x0 {
				x1 = x0 + 1
			}
			var r, g, b, a, n int
			for sy := y0; sy < y1 && sy < src.H; sy++ {
				for sx := x0; sx < x1 && sx < src.W; sx++ {
					px := src.Pix[sy*src.W+sx]
					r += int(px.R) * int(px.A)
					g += int(px.G) * int(px.A)
					b += int(px.B) * int(px.A)
					a += int(px.A)
					n++
				}
			}
			if n == 0 || a == 0 {
				continue
			}
			dst.Pix[y*w+x] = Pixel{R: uint8(r / a), G: uint8(g / a), B: uint8(b / a), A: uint8(a / n)}
		}
	}
	return dst
}

// Frame is one picture of an animation: lines of text, or pixels.
type Frame struct {
	Lines []string
	Img   *Pixmap
	Hold  time.Duration // how long it stays; 0 = one step of the pack's fps
}

// Anim is the pictures of one mood, played in a loop.
type Anim struct{ Frames []Frame }

// Pack is a loaded mascot.
type Pack struct {
	ID    string
	Title string
	Desc  string
	Path  string
	FPS   float64          // frames per second for the frames that have no time of their own (default 4)
	Moods map[string]*Anim // "calm" is always there
}

// Image tells whether the mascot is made of pixels (otherwise it is text).
func (p *Pack) Image() bool {
	for _, a := range p.Moods {
		for _, f := range a.Frames {
			if f.Img != nil {
				return true
			}
		}
	}
	return false
}

// TextWidth is the width in columns of the widest text picture of the mascot (0 for pictures made of
// pixels). The interface centres by it, so the mascot does not jump sideways between frames.
func (p *Pack) TextWidth() int {
	w := 0
	for _, a := range p.Moods {
		for _, f := range a.Frames {
			for _, l := range f.Lines {
				w = max(w, utf8.RuneCountInString(l))
			}
		}
	}
	return w
}

// Animated tells whether any mood has more than one frame.
func (p *Pack) Animated() bool {
	for _, a := range p.Moods {
		if len(a.Frames) > 1 {
			return true
		}
	}
	return false
}

func (p *Pack) defaultHold() time.Duration {
	if p.FPS > 0 {
		return max(minHold, time.Duration(float64(time.Second)/p.FPS))
	}
	return 250 * time.Millisecond
}

func holdOf(f Frame, def time.Duration) time.Duration {
	if f.Hold > 0 {
		return max(f.Hold, minHold)
	}
	return def
}

// Frame is the picture to show for the mood after the mascot has been on screen for elapsed.
func (p *Pack) Frame(mood string, elapsed time.Duration) *Frame {
	if p == nil {
		return nil
	}
	a := p.Moods[mood]
	if a == nil || len(a.Frames) == 0 {
		a = p.Moods["calm"]
	}
	if a == nil || len(a.Frames) == 0 {
		return nil
	}
	if len(a.Frames) == 1 {
		return &a.Frames[0]
	}
	def := p.defaultHold()
	var total time.Duration
	for _, f := range a.Frames {
		total += holdOf(f, def)
	}
	if total <= 0 {
		return &a.Frames[0]
	}
	if elapsed < 0 {
		elapsed = 0
	}
	t := elapsed % total
	for i := range a.Frames {
		h := holdOf(a.Frames[i], def)
		if t < h {
			return &a.Frames[i]
		}
		t -= h
	}
	return &a.Frames[len(a.Frames)-1]
}

// Info describes a mascot for lists (the settings page).
type Info struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Desc     string `json:"description,omitempty"`
	Kind     string `json:"kind"` // builtin | text | image
	Frames   int    `json:"frames"`
	Animated bool   `json:"animated"`
	Builtin  bool   `json:"builtin"`
	Error    string `json:"error,omitempty"`
}

// meta is mascot.json.
type meta struct {
	Name    string         `json:"name"`
	Desc    string         `json:"description"`
	FPS     float64        `json:"fps"`
	FrameMS map[string]int `json:"frame_ms"`
}

func readMeta(dir string) meta {
	var m meta
	if b, err := os.ReadFile(filepath.Join(dir, "mascot.json")); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	if m.FPS < 0 || m.FPS > 30 {
		m.FPS = 0
	}
	return m
}

// supported says what the file is: "text", "image" or "" (not a mascot file).
func supported(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".txt", ".asc", ".ascii", ".art":
		return "text"
	case ".png", ".jpg", ".jpeg", ".gif":
		return "image"
	}
	return ""
}

func stem(name string) string { return strings.TrimSuffix(name, filepath.Ext(name)) }

func title(id string) string {
	id = strings.NewReplacer("-", " ", "_", " ").Replace(id)
	r := []rune(id)
	if len(r) == 0 {
		return id
	}
	return strings.ToUpper(string(r[:1])) + string(r[1:])
}

// IsBuiltin tells whether the name asks for the built-in pixel mascot.
func IsBuiltin(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", BuiltinID, "builtin", "built-in", "default":
		return true
	}
	return false
}

func looksLikePath(name string) bool {
	return strings.ContainsAny(name, `/\`) || strings.HasPrefix(name, "~") || filepath.IsAbs(name)
}

// locate finds the file or folder a name stands for: a path, or the name of an entry in the
// mascots folder (with or without its extension, any case).
func locate(home, name string) (path, id string, err error) {
	if looksLikePath(name) {
		p := name
		if strings.HasPrefix(p, "~") {
			if h, herr := os.UserHomeDir(); herr == nil {
				p = filepath.Join(h, strings.TrimPrefix(strings.TrimPrefix(p, "~"), "/"))
			}
		}
		abs, aerr := filepath.Abs(p)
		if aerr != nil {
			return "", "", aerr
		}
		st, serr := os.Stat(abs)
		if serr != nil {
			return "", "", fmt.Errorf("mascot %q: %v", name, serr)
		}
		id = filepath.Base(abs)
		if !st.IsDir() {
			id = stem(id)
		}
		return abs, id, nil
	}
	entries, rerr := os.ReadDir(Dir(home))
	if rerr != nil {
		return "", "", fmt.Errorf("mascot %q is not in %s", name, Dir(home))
	}
	want := strings.ToLower(name)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		eid := e.Name()
		if !e.IsDir() {
			if supported(e.Name()) == "" {
				continue
			}
			eid = stem(e.Name())
		}
		if strings.ToLower(eid) == want || strings.ToLower(e.Name()) == want {
			return filepath.Join(Dir(home), e.Name()), eid, nil
		}
	}
	return "", "", fmt.Errorf("mascot %q is not in %s", name, Dir(home))
}

// Load loads the mascot a name stands for (see the package comment). The built-in mascot has no pack:
// Load returns nil and no error for it.
func Load(home, name string) (*Pack, error) {
	name = strings.TrimSpace(name)
	if IsBuiltin(name) {
		return nil, nil
	}
	path, id, err := locate(home, name)
	if err != nil {
		return nil, err
	}
	return loadPath(path, id)
}

func loadPath(path, id string) (*Pack, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if st.IsDir() {
		return loadDir(path, id)
	}
	frames, err := loadFile(path)
	if err != nil {
		return nil, err
	}
	p := &Pack{ID: id, Title: title(id), Path: path, Moods: map[string]*Anim{"calm": {Frames: frames}}}
	return p, nil
}

func loadDir(dir, id string) (*Pack, error) {
	m := readMeta(dir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	p := &Pack{ID: id, Title: title(id), Path: dir, FPS: m.FPS, Desc: m.Desc, Moods: map[string]*Anim{}}
	if m.Name != "" {
		p.Title = m.Name
	}
	moodEntry := map[string]os.DirEntry{}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		s := strings.ToLower(e.Name())
		if !e.IsDir() {
			if supported(e.Name()) == "" {
				continue
			}
			s = strings.ToLower(stem(e.Name()))
		}
		if isMood(s) {
			moodEntry[s] = e
		}
	}
	if len(moodEntry) == 0 {
		frames, ferr := loadFrames(dir, dir, m)
		if ferr != nil {
			return nil, ferr
		}
		p.Moods["calm"] = &Anim{Frames: frames}
		return p, nil
	}
	var firstErr error
	for mood, e := range moodEntry {
		full := filepath.Join(dir, e.Name())
		var frames []Frame
		var lerr error
		if e.IsDir() {
			frames, lerr = loadFrames(full, dir, m)
		} else {
			frames, lerr = loadFile(full)
			if lerr == nil && len(frames) == 1 {
				applyHold(frames, relPath(dir, full), m)
			}
		}
		if lerr != nil {
			if firstErr == nil {
				firstErr = lerr
			}
			continue
		}
		p.Moods[mood] = &Anim{Frames: frames}
	}
	if _, ok := p.Moods["calm"]; !ok {
		// no calm of its own: the first mood that loaded (in the order of Moods) stands in for it
		for _, mood := range Moods {
			if a := p.Moods[mood]; a != nil {
				p.Moods["calm"] = a
				break
			}
		}
	}
	if len(p.Moods) == 0 {
		if firstErr == nil {
			firstErr = errors.New("no pictures")
		}
		return nil, firstErr
	}
	return p, nil
}

func relPath(root, full string) string {
	rel, err := filepath.Rel(root, full)
	if err != nil {
		return filepath.Base(full)
	}
	return filepath.ToSlash(rel)
}

// applyHold sets the time of frames[0] from "frame_ms" of mascot.json.
func applyHold(frames []Frame, rel string, m meta) {
	if len(frames) != 1 || m.FrameMS == nil {
		return
	}
	if ms, ok := m.FrameMS[rel]; ok && ms > 0 {
		frames[0].Hold = time.Duration(ms) * time.Millisecond
	}
}

// loadFrames reads the pictures of a folder in natural order of their names.
func loadFrames(dir, root string, m meta) ([]Frame, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") || supported(e.Name()) == "" {
			continue
		}
		names = append(names, e.Name())
	}
	sort.Slice(names, func(i, j int) bool { return naturalLess(names[i], names[j]) })
	var out []Frame
	var firstErr error
	for _, n := range names {
		if len(out) >= maxFrames {
			break
		}
		full := filepath.Join(dir, n)
		fr, ferr := loadFile(full)
		if ferr != nil {
			if firstErr == nil {
				firstErr = ferr
			}
			continue
		}
		if len(fr) == 1 {
			applyHold(fr, relPath(root, full), m)
		}
		out = append(out, fr...)
	}
	if len(out) == 0 {
		if firstErr != nil {
			return nil, firstErr
		}
		return nil, fmt.Errorf("%s has no pictures (.txt, .png, .jpg or .gif)", dir)
	}
	if len(out) > maxFrames {
		out = out[:maxFrames]
	}
	return out, nil
}

// loadFile reads one file: one frame, or all the frames of a GIF.
func loadFile(path string) ([]Frame, error) {
	switch supported(path) {
	case "text":
		st, err := os.Stat(path)
		if err != nil {
			return nil, err
		}
		if st.Size() > maxTextBytes {
			return nil, fmt.Errorf("%s is too big for a mascot (over %d KB)", filepath.Base(path), maxTextBytes>>10)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		lines := CleanArt(string(b))
		if len(lines) == 0 {
			return nil, fmt.Errorf("%s is empty", filepath.Base(path))
		}
		return []Frame{{Lines: lines}}, nil
	case "image":
		return loadImage(path)
	}
	return nil, fmt.Errorf("%s: not a text or image file", filepath.Base(path))
}

// CleanArt turns the text of an art file into lines that are safe to print: tabs become spaces,
// control characters (and with them every terminal escape) are dropped, the size is limited.
func CleanArt(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.ReplaceAll(s, "\t", "    ")
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		l = strings.Map(func(r rune) rune {
			if r < 32 || r == 127 || (r >= 0x80 && r < 0xA0) {
				return -1
			}
			return r
		}, l)
		l = strings.TrimRight(l, " ")
		if rs := []rune(l); len(rs) > maxCols {
			l = string(rs[:maxCols])
		}
		lines[i] = l
	}
	for len(lines) > 0 && lines[0] == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > maxLines {
		lines = lines[:maxLines]
	}
	return lines
}

func digitRun(s string) int {
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	return n
}

// naturalLess orders names the way a person would: frame2 before frame10.
func naturalLess(a, b string) bool {
	a, b = strings.ToLower(a), strings.ToLower(b)
	for a != "" && b != "" {
		da, db := digitRun(a), digitRun(b)
		if da > 0 && db > 0 {
			na, nb := strings.TrimLeft(a[:da], "0"), strings.TrimLeft(b[:db], "0")
			if len(na) != len(nb) {
				return len(na) < len(nb)
			}
			if na != nb {
				return na < nb
			}
			a, b = a[da:], b[db:]
			continue
		}
		if a[0] != b[0] {
			return a[0] < b[0]
		}
		a, b = a[1:], b[1:]
	}
	return len(a) < len(b)
}

// List is every mascot that can be chosen: the built-in one first, then what is in the mascots folder.
func List(home string) []Info {
	out := []Info{{
		ID: BuiltinID, Title: "Relay", Kind: "builtin", Frames: 1, Animated: true, Builtin: true,
		Desc: "The pixel mascot. It changes colour with the mode and shows every mood.",
	}}
	entries, err := os.ReadDir(Dir(home))
	if err != nil {
		return out
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		id := e.Name()
		if !e.IsDir() {
			if supported(e.Name()) == "" {
				continue
			}
			id = stem(e.Name())
		}
		if strings.EqualFold(id, BuiltinID) {
			continue // the name is taken by the built-in mascot
		}
		info := Info{ID: id, Title: title(id), Kind: "text"}
		p, lerr := loadPath(filepath.Join(Dir(home), e.Name()), id)
		if lerr != nil {
			info.Error = lerr.Error()
			out = append(out, info)
			continue
		}
		info.Title, info.Desc = p.Title, p.Desc
		if p.Image() {
			info.Kind = "image"
		}
		if a := p.Moods["calm"]; a != nil {
			info.Frames = len(a.Frames)
		}
		info.Animated = p.Animated()
		out = append(out, info)
	}
	return out
}

// Stamp is a short text that changes when the files of the mascots folder (or of the folder or file
// a path in the setting points to) change. The interface compares it every few seconds, so a mascot you
// add or edit appears without a restart.
func Stamp(home, name string) string {
	h := fnv.New64a()
	stampPath(h, Dir(home), 0)
	if name = strings.TrimSpace(name); name != "" && looksLikePath(name) {
		if path, _, err := locate(home, name); err == nil {
			stampPath(h, path, 0)
		}
	}
	return fmt.Sprintf("%x", h.Sum64())
}

type hasher interface {
	Write(p []byte) (int, error)
}

func stampPath(h hasher, path string, depth int) {
	st, err := os.Stat(path)
	if err != nil {
		_, _ = fmt.Fprintf(h, "%s:missing;", path)
		return
	}
	_, _ = fmt.Fprintf(h, "%s:%d:%d;", filepath.Base(path), st.Size(), st.ModTime().UnixNano())
	if !st.IsDir() || depth >= 3 {
		return
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return
	}
	if len(entries) > 300 {
		entries = entries[:300]
	}
	for _, e := range entries {
		stampPath(h, filepath.Join(path, e.Name()), depth+1)
	}
}
