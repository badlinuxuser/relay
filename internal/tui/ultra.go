package tui

import (
	"os"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Ultra-Coding keeps the maximum sprite set and uses the three non-maximum mode colours.
func spriteKey(mode string) string {
	if mode == "ultra" {
		return "maximum"
	}
	return mode
}

// reducedMotion is true when the user asked for no animation (RELAY_REDUCED_MOTION=1 or NO_MOTION).
func reducedMotion() bool {
	for _, k := range []string{"RELAY_REDUCED_MOTION", "NO_MOTION"} {
		if v := os.Getenv(k); v != "" && v != "0" && !strings.EqualFold(v, "false") {
			return true
		}
	}
	return false
}

// ultraTheme cycles smoothly through the ordinary mode accents: green -> purple -> red -> green.
// The background remains stable; only the accent colours move. Reduced-motion users get green.
func ultraTheme(frame int) theme {
	accent := ultraPaletteColor(frame)
	soft := mixHex("#0E0B14", accent, 0.48)
	return withCard(theme{name: "ultra", accent: accent, soft: soft, bg: "#0E0B14"})
}

var ultraPalette = []string{"#67DD5D", "#A07CFF", "#FF4D6A", "#67DD5D"}

func ultraPaletteColor(frame int) string {
	if reducedMotion() {
		return ultraPalette[0]
	}
	const framesPerSegment = 80
	const cycle = framesPerSegment * 3
	pos := frame % cycle
	if pos < 0 {
		pos += cycle
	}
	segment := pos / framesPerSegment
	p := float64(pos%framesPerSegment) / framesPerSegment
	return mixHex(ultraPalette[segment], ultraPalette[segment+1], p)
}

// spectrumText paints each letter in another colour of the spectrum.
func spectrumText(s string, frame int, speed float64, bold bool) string {
	return spectrumTextU(s, frame, speed, bold, false)
}

// spectrumTextU is spectrumText, optionally underlined. The underline is part of the style of each
// letter: a coloured string must never be put into another style (the escape codes would be broken).
func spectrumTextU(s string, frame int, speed float64, bold, underline bool) string {
	var b strings.Builder
	i := 0
	for _, r := range s {
		h := float64(i) * 0.06
		if !reducedMotion() {
			h += float64(frame) * speed
		}
		st := lipgloss.NewStyle().Foreground(lipgloss.Color(hsvToHex(h, 0.7, 1))).Bold(bold).Underline(underline)
		b.WriteString(st.Render(string(r)))
		i++
	}
	return b.String()
}

// ultraLabel uses the same green -> purple -> red palette as the Ultra theme. The gradient itself
// moves along the word as m.frame advances (the same clock that drives the header's redraw), so it
// visibly flows instead of sitting at one fixed color per letter.
func (m model) ultraLabel() string {
	const label = "ultracode"
	var b strings.Builder
	runes := []rune(label)
	for i, r := range runes {
		position := 0
		if len(runes) > 1 {
			position = i * 239 / (len(runes) - 1)
		}
		color := ultraPaletteColor(position + m.frame)
		b.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(color)).Bold(true).Render(string(r)))
	}
	return b.String()
}
