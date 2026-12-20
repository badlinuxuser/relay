package tui

import (
	"strings"
	"time"

	"relay/internal/config"
	mpkg "relay/internal/mascot"
)

// mascotHolder keeps the mascot chosen in the settings (settings.json: mascot_name, or the /settings
// page) loaded. Every few seconds it looks at the mascots folder, so a mascot you add or edit shows up
// without a restart. It is a pointer in the model: the interface is drawn from copies of the model.
type mascotHolder struct {
	name    string
	stamp   string
	pack    *mpkg.Pack // nil: the built-in pixel mascot (or the chosen one could not be loaded, see err)
	err     string
	checked time.Time
	loaded  bool
}

const mascotRecheck = 2500 * time.Millisecond

func (h *mascotHolder) sync(name string, now time.Time) {
	claudeTint = strings.EqualFold(strings.TrimSpace(name), "claude")
	if h.loaded && name == h.name && now.Sub(h.checked) < mascotRecheck {
		return
	}
	h.checked = now
	home, err := config.Home()
	if err != nil {
		h.name, h.loaded, h.pack, h.err = name, true, nil, err.Error()
		return
	}
	stamp := mpkg.Stamp(home, name)
	if h.loaded && name == h.name && stamp == h.stamp {
		return
	}
	h.name, h.stamp, h.loaded = name, stamp, true
	pack, lerr := mpkg.Load(home, name)
	if lerr != nil {
		h.pack, h.err = nil, lerr.Error()
		return
	}
	h.pack, h.err = pack, ""
}

// legacyArt is the picture written into settings.json by hand (mascot_art): it counts only while the
// mascot is the built-in one.
func (m model) legacyArt() string {
	s := m.appSettings()
	if mpkg.IsBuiltin(s.MascotName) {
		return s.MascotArt
	}
	return ""
}

// packArt draws the picture of the chosen mascot for the mood at this moment, one string per row, centred
// in avail columns. Text is plain (the caller paints it with the accent colour); a picture made of pixels
// comes back already coloured.
func (m model) packArt(maxCols, maxRows, avail int, mood, card string) []string {
	pk := m.mv.pack
	if pk == nil || maxRows < 3 || maxCols < 4 {
		return nil
	}
	elapsed := time.Duration(m.frame) * frameDur
	if reducedMotion() {
		elapsed = 0
	}
	fr := pk.Frame(mood, elapsed)
	if fr == nil {
		return nil
	}
	if fr.Img != nil {
		px := fr.Img.Fit(maxCols, maxRows)
		if px == nil {
			return nil
		}
		pad := strings.Repeat(" ", max(0, (avail-px.W)/2))
		var out []string
		for _, l := range strings.Split(renderPixmap(px, card), "\n") {
			out = append(out, pad+l)
		}
		return out
	}
	lines := fr.Lines
	if len(lines) > maxRows {
		lines = lines[:maxRows]
	}
	pad := strings.Repeat(" ", max(0, (avail-pk.TextWidth())/2))
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		out = append(out, pad+l)
	}
	return out
}
