package server

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"strings"

	"relay/internal/mascot"
)

// The mascots for the settings page: the list, and a preview of each (text frames, or a PNG of the
// first picture). The mascots themselves are files in <home>/mascots (see internal/mascot).

type mascotListView struct {
	Dir      string        `json:"dir"`
	Selected string        `json:"selected"`
	Mascots  []mascot.Info `json:"mascots"`
}

type mascotPreview struct {
	ID     string     `json:"id"`
	Title  string     `json:"title"`
	FPS    float64    `json:"fps"`
	Frames [][]string `json:"frames,omitempty"` // text: the frames of the calm animation
	HoldMS []int      `json:"hold_ms,omitempty"`
	Image  string     `json:"image,omitempty"` // a data: URL of a PNG: pictures made of pixels (the first one)
	Images []string   `json:"images,omitempty"` // all the pictures of the animation, for the preview
}

func (s *Server) handleMascotList(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, mascotListView{
		Dir:      mascot.Dir(s.home),
		Selected: s.set.Get().MascotName,
		Mascots:  mascot.List(s.home),
	})
}

func (s *Server) handleMascotPreview(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if strings.ContainsAny(id, `/\`) || strings.HasPrefix(id, "~") {
		httpErr(w, 400, "the preview is for the mascots of the mascots folder, by name")
		return
	}
	pk, err := mascot.Load(s.home, id)
	if err != nil {
		httpErr(w, 404, err.Error())
		return
	}
	if pk == nil {
		writeJSON(w, 200, mascotPreview{ID: mascot.BuiltinID, Title: "Relay"})
		return
	}
	v := mascotPreview{ID: pk.ID, Title: pk.Title, FPS: pk.FPS}
	if a := pk.Moods["calm"]; a != nil {
		for i, f := range a.Frames {
			if i >= 16 {
				break
			}
			if f.Img != nil {
				url := pngDataURL(f.Img)
				if v.Image == "" {
					v.Image = url
				}
				v.Images = append(v.Images, url)
				v.HoldMS = append(v.HoldMS, int(f.Hold.Milliseconds()))
				continue
			}
			v.Frames = append(v.Frames, f.Lines)
			v.HoldMS = append(v.HoldMS, int(f.Hold.Milliseconds()))
		}
	}
	writeJSON(w, 200, v)
}

// pngDataURL turns a picture into a data: URL (the settings page allows images from data: only).
func pngDataURL(p *mascot.Pixmap) string {
	small := p.Fit(48, 24)
	if small == nil {
		return ""
	}
	im := image.NewNRGBA(image.Rect(0, 0, small.W, small.H))
	for y := 0; y < small.H; y++ {
		for x := 0; x < small.W; x++ {
			px := small.At(x, y)
			im.SetNRGBA(x, y, color.NRGBA{R: px.R, G: px.G, B: px.B, A: px.A})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, im); err != nil {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}
