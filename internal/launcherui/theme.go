package launcherui

import (
	"fmt"
	"strconv"
	"strings"
)

// Theme is the colours of the launcher: the same accent as the interface has in the mode.
type Theme struct {
	Accent string // titles, the marker, the search cursor
	Soft   string // the frame
	Bg     string // the background of the interface (the highlight of a row is the accent faintly mixed into it)
}

// ThemeFor gives the colours of a mode (small, medium, hard, maximum, ultra), the same as the interface
// uses. Anything else is small (green). The interface lets the colours of maximum run through the rainbow;
// a launcher stays on one of them.
func ThemeFor(mode string) Theme {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "medium":
		return Theme{Accent: "#A07CFF", Soft: "#5B3FB0", Bg: "#110E1F"}
	case "hard":
		return Theme{Accent: "#FF4D6A", Soft: "#A02A40", Bg: "#180C11"}
	case "maximum", "ultra":
		return Theme{Accent: "#6FD0FF", Soft: "#7A6BC9", Bg: "#0F1014"}
	}
	return Theme{Accent: "#67DD5D", Soft: "#2E8B3E", Bg: "#0C1510"}
}

// ClaudeSmall is the small mode when the Claude mascot is chosen: orange, a nod to Claude Code.
func ClaudeSmall() Theme { return Theme{Accent: "#E8845F", Soft: "#A4502F", Bg: "#150E0B"} }

// ThemeForMascot is ThemeFor, except that the small mode with the mascot "claude" is orange (the
// interface does the same).
func ThemeForMascot(mode, mascot string) Theme {
	m := strings.ToLower(strings.TrimSpace(mode))
	if (m == "" || m == "small") && strings.EqualFold(strings.TrimSpace(mascot), "claude") {
		return ClaudeSmall()
	}
	return ThemeFor(mode)
}

// Highlight is the background of the chosen row: a little of the accent on the dark background.
func (t Theme) Highlight() string { return Mix(t.Bg, t.Accent, 0.2) }

func parseHex(s string) (r, g, b uint8) {
	s = strings.TrimPrefix(s, "#")
	if len(s) != 6 {
		return 0, 0, 0
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return 0, 0, 0
	}
	return uint8(v >> 16), uint8(v >> 8), uint8(v)
}

// Mix blends two colours ("#rrggbb"): p = 0 is a, p = 1 is b.
func Mix(a, b string, p float64) string {
	ar, ag, ab := parseHex(a)
	br, bg, bb := parseHex(b)
	m := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*p) }
	return fmt.Sprintf("#%02x%02x%02x", m(ar, br), m(ag, bg), m(ab, bb))
}
