package tui

import (
	"math"
	"os"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Ultra-Coding is drawn with the maximum sprites; its own colours are animated in themeFor.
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

// ultraTheme: the whole spectrum runs through the accent, faster than in maximum, and the light
// pulses. With reduced motion the colours stand still.
func ultraTheme(t int) theme {
	if reducedMotion() {
		return withCard(theme{name: "ultra", accent: "#C77DFF", soft: "#6B4FA0", bg: "#0E0B14"})
	}
	h := math.Mod(float64(t)*0.03, 1)
	pulse := 0.88 + 0.12*math.Sin(float64(t)*0.2)
	return withCard(theme{name: "ultra", accent: hsvToHex(h, 0.7, pulse), soft: hsvToHex(h+0.33, 0.5, 0.62), bg: "#0E0B14"})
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

// ultraLabel is the mode name in the header: the spectrum, moving slowly.
func (m model) ultraLabel() string {
	return spectrumText("ultra-coding", m.frame, 0.02, true)
}
