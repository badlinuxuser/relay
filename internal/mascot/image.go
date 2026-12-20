package mascot

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	_ "image/jpeg" // registers the decoder for image.Decode
	_ "image/png"  // registers the decoder for image.Decode
	"os"
	"path/filepath"
	"strings"
	"time"
)

// loadImage reads a PNG, JPEG or GIF. A GIF gives one frame for every picture of the animation,
// with the time the file asks for.
func loadImage(path string) ([]Frame, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if strings.EqualFold(filepath.Ext(path), ".gif") {
		g, gerr := gif.DecodeAll(f)
		if gerr != nil {
			return nil, fmt.Errorf("%s: %v", filepath.Base(path), gerr)
		}
		return gifFrames(g)
	}
	im, _, derr := image.Decode(f)
	if derr != nil {
		return nil, fmt.Errorf("%s: %v", filepath.Base(path), derr)
	}
	return []Frame{{Img: shrink(pixmapFromImage(im))}}, nil
}

// pixmapFromImage copies any image into a Pixmap with straight (not premultiplied) colours.
func pixmapFromImage(im image.Image) *Pixmap {
	b := im.Bounds()
	w, h := b.Dx(), b.Dy()
	p := &Pixmap{W: w, H: h, Pix: make([]Pixel, w*h)}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, bl, a := im.At(b.Min.X+x, b.Min.Y+y).RGBA() // 16 bits, premultiplied
			if a == 0 {
				continue
			}
			p.Pix[y*w+x] = Pixel{
				R: uint8((r * 0xffff / a) >> 8),
				G: uint8((g * 0xffff / a) >> 8),
				B: uint8((bl * 0xffff / a) >> 8),
				A: uint8(a >> 8),
			}
		}
	}
	return p
}

// shrink makes a very big picture smaller when it is loaded: nobody sees the difference in a
// terminal, and a frame of a long GIF stays small in memory.
func shrink(p *Pixmap) *Pixmap {
	if p.W <= 0 || p.H <= 0 {
		return p
	}
	longest := max(p.W, p.H)
	if longest <= maxSource {
		return p
	}
	w := max(1, p.W*maxSource/longest)
	h := max(1, p.H*maxSource/longest)
	return resample(p, w, h)
}

// gifFrames puts the pieces of a GIF together on one canvas, the way a viewer does, and gives one
// finished picture for each step of the animation.
func gifFrames(g *gif.GIF) ([]Frame, error) {
	if len(g.Image) == 0 {
		return nil, fmt.Errorf("the GIF has no pictures")
	}
	w, h := g.Config.Width, g.Config.Height
	if w <= 0 || h <= 0 {
		b := g.Image[0].Bounds()
		w, h = b.Max.X, b.Max.Y
	}
	canvas := image.NewRGBA(image.Rect(0, 0, w, h))
	var out []Frame
	for i, img := range g.Image {
		if len(out) >= maxFrames {
			break
		}
		var saved *image.RGBA
		disposal := byte(0)
		if i < len(g.Disposal) {
			disposal = g.Disposal[i]
		}
		if disposal == gif.DisposalPrevious {
			saved = image.NewRGBA(canvas.Bounds())
			copy(saved.Pix, canvas.Pix)
		}
		draw.Draw(canvas, img.Bounds(), img, img.Bounds().Min, draw.Over)
		snapshot := image.NewRGBA(canvas.Bounds())
		copy(snapshot.Pix, canvas.Pix)
		fr := Frame{Img: shrink(pixmapFromImage(snapshot))}
		if i < len(g.Delay) && g.Delay[i] > 0 {
			fr.Hold = time.Duration(g.Delay[i]) * 10 * time.Millisecond
		}
		out = append(out, fr)
		switch disposal {
		case gif.DisposalBackground:
			draw.Draw(canvas, img.Bounds(), image.NewUniform(color.Transparent), image.Point{}, draw.Src)
		case gif.DisposalPrevious:
			if saved != nil {
				copy(canvas.Pix, saved.Pix)
			}
		}
	}
	return out, nil
}
