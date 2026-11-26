package tui

import (
	"math"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// The BOOM effect: when Ultra-Coding is switched on, a burst of colour flies out of the middle of the
// screen (when it is switched off, the burst is drawn flying in). The colours are those of the name
// of the mode: the same spectrum, made by the same function.

const boomTicks = 22 // ticks of 120 ms: about 2.6 seconds

// boomActive tells whether the effect is on the screen at frame.
func (m model) boomActive() bool {
	return m.boomStart > 0 && m.frame-m.boomStart >= 0 && m.frame-m.boomStart < boomTicks && !reducedMotion()
}

type boomCell struct {
	r   rune
	hue float64
}

func frac(x float64) float64 { return x - math.Floor(x) }

// boomCells places the particles and the shock ring for tick t (0..boomTicks).
func boomCells(w, h, t int, out bool) map[[2]int]boomCell {
	cells := map[[2]int]boomCell{}
	if w < 10 || h < 3 {
		return cells
	}
	tt := t
	if !out { // switched off: everything flies in
		tt = boomTicks - t
	}
	cx, cy := float64(w)/2, float64(h)/2
	life := float64(tt) / float64(boomTicks)
	put := func(x, y float64, r rune, hue float64) {
		ix, iy := int(math.Round(x)), int(math.Round(y))
		if ix >= 0 && ix < w && iy >= 0 && iy < h {
			cells[[2]int{ix, iy}] = boomCell{r, hue}
		}
	}
	const n = 90
	for k := 0; k < n; k++ {
		ang := 2*math.Pi*float64(k)/n + 0.35*math.Sin(float64(k)*12.9898)
		speed := 0.8 + 1.7*frac(math.Sin(float64(k)*78.233)*43758.5453)
		r := speed * float64(tt) * 1.7
		glyph := '·'
		switch {
		case life < 0.25:
			glyph = '✹'
		case life < 0.5:
			glyph = '✦'
		case life < 0.75:
			glyph = '•'
		}
		put(cx+r*math.Cos(ang)*2.1, cy+r*math.Sin(ang)*0.95, glyph, float64(k)/n)
	}
	ring := float64(tt) * 1.5
	for k := 0; k < 72; k++ {
		ang := 2 * math.Pi * float64(k) / 72
		put(cx+ring*math.Cos(ang)*2.1, cy+ring*math.Sin(ang)*0.95, '◦', float64(k)/72)
	}
	return cells
}

// boomRows draws the effect over the whole feed. ok is false when it is not on.
func (m model) boomRows(w, h int, st styles) ([]string, bool) {
	if !m.boomActive() {
		return nil, false
	}
	t := m.frame - m.boomStart
	cells := boomCells(w, h, t, m.boomOn)
	rows := make([]string, h)
	for y := 0; y < h; y++ {
		var b strings.Builder
		for x := 0; x < w; x++ {
			c, ok := cells[[2]int{x, y}]
			if !ok {
				b.WriteByte(' ')
				continue
			}
			col := hsvToHex(c.hue+float64(m.frame)*0.02, 0.7, 1)
			b.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(col)).Render(string(c.r)))
		}
		rows[y] = b.String()
	}
	word, sub := "B O O M !", "ULTRA-CODING"
	if !m.boomOn {
		word, sub = "· · ·  o f f  · · ·", "ultra-coding is off"
	}
	// the words in the middle: first the big one, then the name of the mode
	put := func(row int, text string) {
		if row < 0 || row >= h {
			return
		}
		pad := max(0, (w-runeLen(text))/2)
		rows[row] = strings.Repeat(" ", pad) + spectrumText(text, m.frame, 0.09, true)
	}
	if t < boomTicks-6 {
		put(h/2, word)
	}
	if t > 2 {
		put(h/2+1, sub)
	}
	return rows, true
}
