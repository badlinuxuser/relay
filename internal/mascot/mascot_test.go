package mascot

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func seedDefaults(t *testing.T, home string) {
	t.Helper()
	files := Defaults()
	if len(files) == 0 {
		t.Fatal("no base mascots are embedded")
	}
	for _, f := range files {
		write(t, filepath.Join(home, filepath.FromSlash(f.Rel)), string(f.Data))
	}
}

func TestNaturalOrder(t *testing.T) {
	if !naturalLess("2.txt", "10.txt") || naturalLess("10.txt", "2.txt") {
		t.Error("2 must come before 10")
	}
	if !naturalLess("frame-01.txt", "frame-2.txt") {
		t.Error("leading zeros do not count")
	}
	if naturalLess("a", "a") {
		t.Error("equal names are not less")
	}
}

func TestCleanArtDropsEscapesAndLimits(t *testing.T) {
	got := CleanArt("\n\x1b[31mred\x1b[0m\tx  \r\nsecond\n\n")
	if len(got) != 2 || strings.ContainsRune(got[0], 0x1b) {
		t.Fatalf("lines: %q", got)
	}
	if got[0] != "[31mred[0m    x" {
		t.Errorf("escape characters must go, tabs become spaces: %q", got[0])
	}
	long := strings.Repeat("x", 500)
	if l := []rune(CleanArt(long)[0]); len(l) != maxCols {
		t.Errorf("a line is cut at %d columns, got %d", maxCols, len(l))
	}
	many := strings.Repeat("a\n", 100)
	if n := len(CleanArt(many)); n != maxLines {
		t.Errorf("at most %d lines, got %d", maxLines, n)
	}
}

func TestBaseMascotsLoad(t *testing.T) {
	home := t.TempDir()
	seedDefaults(t, home)
	infos := List(home)
	if len(infos) != 3 || infos[0].ID != BuiltinID || !infos[0].Builtin {
		t.Fatalf("the base mascots are relay (built in), claude and linux: %+v", infos)
	}
	for _, in := range infos[1:] {
		if in.Error != "" || in.Kind != "image" || !in.Animated || in.Frames != 2 {
			t.Errorf("%s must be a picture with two frames (open eyes, blink): %+v", in.ID, in)
		}
	}
	if infos[1].ID != "claude" || infos[2].ID != "linux" {
		t.Errorf("order: %s %s", infos[1].ID, infos[2].ID)
	}
	for _, id := range []string{"Claude", "linux"} { // the name is case-insensitive
		p, err := Load(home, id)
		if err != nil || p == nil {
			t.Fatalf("Load %s: %v", id, err)
		}
		fr := p.Frame("calm", 0)
		if fr == nil || fr.Img == nil || fr.Img.W != 44 || fr.Img.H != 36 {
			t.Errorf("%s is drawn on the canvas of the relay sprite, 44x36 pixels: %+v", id, fr)
		}
		for _, mood := range Moods {
			if p.Frame(mood, 0) == nil {
				t.Errorf("%s has no picture for %q", id, mood)
			}
		}
	}
}

func TestBlinkTimingAndLooping(t *testing.T) {
	home := t.TempDir()
	seedDefaults(t, home)
	p, err := Load(home, "claude")
	if err != nil {
		t.Fatal(err)
	}
	open := p.Frame("calm", 0)
	if p.Frame("calm", 3000*time.Millisecond) != open {
		t.Error("the eyes stay open for the first 3.2 seconds")
	}
	blink := p.Frame("calm", 3250*time.Millisecond)
	if blink == open || blink.Img == open.Img {
		t.Error("then the blink")
	}
	if p.Frame("calm", 3200*time.Millisecond+160*time.Millisecond) != open {
		t.Error("and the animation loops")
	}
	if p.Frame("tired", 0) != open {
		t.Error("a mascot with one animation shows it in every mood")
	}
}

func TestMoodsAndFolderFps(t *testing.T) {
	home := t.TempDir()
	write(t, filepath.Join(Dir(home), "pet", "calm", "1.txt"), "a")
	write(t, filepath.Join(Dir(home), "pet", "calm", "2.txt"), "b")
	write(t, filepath.Join(Dir(home), "pet", "joy.txt"), "J")
	write(t, filepath.Join(Dir(home), "pet", "mascot.json"), `{"name":"My pet","fps":2}`)
	p, err := Load(home, "pet")
	if err != nil {
		t.Fatal(err)
	}
	if p.Title != "My pet" {
		t.Errorf("title: %q", p.Title)
	}
	if got := p.Frame("joy", 0).Lines[0]; got != "J" {
		t.Errorf("a file named after a mood is that mood: %q", got)
	}
	if p.Frame("calm", 0).Lines[0] != "a" || p.Frame("calm", 600*time.Millisecond).Lines[0] != "b" { // fps 2: 500 ms a frame
		t.Error("a folder of frames plays at the fps of mascot.json")
	}
	if p.Frame("surprise", 0).Lines[0] != "a" {
		t.Error("a missing mood shows calm")
	}
}

func TestLoadByPathAndStamp(t *testing.T) {
	home := t.TempDir()
	other := t.TempDir()
	write(t, filepath.Join(other, "mine", "1.txt"), "one")
	write(t, filepath.Join(other, "mine", "10.txt"), "ten")
	write(t, filepath.Join(other, "mine", "2.txt"), "two")
	p, err := Load(home, filepath.Join(other, "mine"))
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, f := range p.Moods["calm"].Frames {
		order = append(order, f.Lines[0])
	}
	if strings.Join(order, ",") != "one,two,ten" {
		t.Errorf("frames in natural order: %v", order)
	}
	before := Stamp(home, filepath.Join(other, "mine"))
	write(t, filepath.Join(other, "mine", "3.txt"), "three")
	if Stamp(home, filepath.Join(other, "mine")) == before {
		t.Error("the stamp must change when a frame is added")
	}
	if _, err := Load(home, "does-not-exist"); err == nil {
		t.Error("an unknown name is an error")
	}
	if p, err := Load(home, ""); p != nil || err != nil {
		t.Error("an empty name is the built-in mascot: no pack, no error")
	}
	if p, err := Load(home, "Relay"); p != nil || err != nil {
		t.Error("\"relay\" is the built-in mascot")
	}
}

func TestImageMascotIsShrunkToFit(t *testing.T) {
	home := t.TempDir()
	im := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for y := 0; y < 20; y++ {
		for x := 0; x < 40; x++ {
			if x < 20 {
				im.Set(x, y, color.RGBA{R: 255, A: 255})
			} // the right half stays transparent
		}
	}
	path := filepath.Join(mascotsPath(home), "red.png")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, im); err != nil {
		t.Fatal(err)
	}
	f.Close()
	p, err := Load(home, "red")
	if err != nil || p == nil || !p.Image() {
		t.Fatalf("Load image: %v", err)
	}
	fr := p.Frame("calm", 0)
	small := fr.Img.Fit(10, 4)
	if small.W > 10 || small.H > 8 || small.H%2 != 0 {
		t.Errorf("fit 10x4 cells: got %dx%d pixels", small.W, small.H)
	}
	if px := small.At(0, 0); px.R < 200 || px.A < 200 {
		t.Errorf("the left side is opaque red: %+v", px)
	}
	if px := small.At(small.W-1, 0); px.A != 0 {
		t.Errorf("the right side is transparent: %+v", px)
	}
	if big := fr.Img.Fit(200, 200); big.W != 40 || big.H != 20 {
		t.Errorf("a picture is never enlarged: %dx%d", big.W, big.H)
	}
}

func mascotsPath(home string) string { return Dir(home) }

func TestBrokenMascotReportsAnError(t *testing.T) {
	home := t.TempDir()
	write(t, filepath.Join(Dir(home), "empty", "readme.md"), "nothing here")
	write(t, filepath.Join(Dir(home), "good.txt"), "ok")
	var bad, good bool
	for _, in := range List(home) {
		switch in.ID {
		case "empty":
			bad = in.Error != ""
		case "good":
			good = in.Error == "" && in.Frames == 1
		}
	}
	if !bad || !good {
		t.Errorf("a folder with no pictures is reported, a text file loads: bad=%v good=%v", bad, good)
	}
}
