// Package settings keeps the user's preferences (settings.json next to config.toml).
// config.toml describes providers, models and processes and is edited by hand;
// settings.json is changed from the /settings page and applies at once.
package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Settings is what the /settings page edits. The zero value is not the default: use Default().
type SidebarSections struct {
	Overview   bool `json:"overview"`
	Processes  bool `json:"processes"`
	Extensions bool `json:"extensions"`
}

// ContextSwitch is the "Context" block of the settings page: what Relay does when the conversation of a
// session grows too big for the model. It moves the work to a new internal session, hands the model a
// saved summary (the full earlier transcript stays on disk, in the session's scratch folder) and goes
// on; for the user it is the same session in the list.
type ContextSwitch struct {
	// Enabled: switch automatically, keeping the context. Off: the old behaviour (old tool results are
	// shortened and the oldest messages left out to fit the window).
	Enabled bool `json:"enabled"`
	// Auto: Relay decides when, from the window of the model (what config.toml says, or what the provider
	// itself reported in an error). Off: switch when the conversation reaches Tokens.
	Auto   bool `json:"auto"`
	Tokens int  `json:"tokens"` // the size at which to switch when Auto is off
}

// Bounds of ContextSwitch.Tokens, and the value a new or broken file gets.
const (
	MinContextTokens     = 4000
	MaxContextTokens     = 2000000
	DefaultContextTokens = 64000
)

type Settings struct {
	// Chat
	ShowThoughts bool   `json:"show_thoughts"` // show the model's reasoning, set apart from the answer
	StreamSpeed  string `json:"stream_speed"`  // instant | fast | normal | slow: how quickly the answer is typed out
	// BuilderView: what to show while the agent builds a tool or a skill. "progress": a progress bar with
	// the stage instead of the model's reasoning; "thoughts": the reasoning and the text as usual.
	BuilderView string `json:"builder_view"`
	// Suggestions: after an answer in the ordinary chat, the active model proposes up to three next
	// prompts as buttons. Costs one short extra request per answer.
	Suggestions bool `json:"suggestions"`
	// SuggestTools: the agent offers to build a tool or a skill when the task needs one that it lacks.
	SuggestTools bool `json:"suggest_tools"`

	// Interface
	Sidebar         string          `json:"sidebar"`          // auto | hidden
	SidebarSections SidebarSections `json:"sidebar_sections"` // visibility of individual sidebar blocks
	Mascot          bool            `json:"mascot"`           // draw the mascot in the side panel
	// MascotName is the mascot: "relay" (the built-in pixel mascot that follows the colour of the mode),
	// the name of a file or folder in <home>/mascots/ (see internal/mascot), or a path to a picture
	// (.txt, .png, .jpg, .gif) or a folder of frames anywhere on the disk. It is chosen on the /settings
	// page or written here by hand; a change shows up within a few seconds.
	MascotName string `json:"mascot_name"`
	// MascotArt is the old way: the text of one static picture inside settings.json. It is used only
	// while MascotName is "relay" and it is not empty.
	MascotArt string `json:"mascot_art,omitempty"`
	TextWidth int    `json:"text_width"` // 0 = the whole width, otherwise wrap the chat at this many columns
	Mouse     bool   `json:"mouse"`      // the interface takes the mouse (clicks, wheel). Off: you can select and copy text freely

	// Launcher
	DefaultMode string            `json:"default_mode"` // "" = the one from config.toml
	Autostart   map[string]bool   `json:"autostart"`    // process name -> start it when Relay starts (overrides config.toml)
	ProcessArgs map[string]string `json:"process_args"` // process name -> extra arguments used when started without any (llamacpp: -m /path/model.gguf)
	KeepBackend bool              `json:"keep_backend"` // leave the background service running when the interface quits

	// Context: automatic change of the internal session with the context kept (see ContextSwitch).
	ContextSwitch ContextSwitch `json:"context_switch"`
}

func Default() Settings {
	return Settings{
		ShowThoughts:    true,
		StreamSpeed:     "normal",
		BuilderView:     "progress",
		SuggestTools:    true,
		Suggestions:     true,
		Sidebar:         "auto",
		SidebarSections: SidebarSections{Overview: true, Processes: true, Extensions: true},
		Mascot:          true,
		MascotName:      "relay",
		Mouse:           true,
		Autostart:       map[string]bool{},
		ProcessArgs:     map[string]string{},
		ContextSwitch:   ContextSwitch{Enabled: true, Auto: true, Tokens: DefaultContextTokens},
	}
}

// SpeedCPS is the typing speed in characters per second (0 = no limit).
func SpeedCPS(speed string) int {
	switch speed {
	case "instant":
		return 0
	case "fast":
		return 900
	case "slow":
		return 80
	}
	return 280
}

// Clean fixes values that are out of range, so a hand-edited file cannot break the interface.
func (s *Settings) Clean() {
	switch s.StreamSpeed {
	case "instant", "fast", "normal", "slow":
	default:
		s.StreamSpeed = "normal"
	}
	switch s.BuilderView {
	case "progress", "thoughts":
	default:
		s.BuilderView = "progress"
	}
	switch s.Sidebar {
	case "auto", "hidden":
	default:
		s.Sidebar = "auto"
	}
	if s.TextWidth != 0 {
		s.TextWidth = min(max(s.TextWidth, 40), 240)
	}
	s.MascotName = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, strings.TrimSpace(s.MascotName))
	if rs := []rune(s.MascotName); len(rs) > 400 {
		s.MascotName = string(rs[:400])
	}
	if s.MascotName == "" {
		s.MascotName = "relay"
	}
	// Keep user-supplied art bounded and terminal-safe. ANSI escapes and control
	// characters are stripped so settings.json cannot inject terminal commands.
	if s.MascotArt != "" {
		lines := strings.Split(strings.ReplaceAll(s.MascotArt, "\r\n", "\n"), "\n")
		if len(lines) > 20 {
			lines = lines[:20]
		}
		for i, line := range lines {
			line = strings.Map(func(r rune) rune {
				if (r < 32 && r != '\n' && r != '\t') || r == 127 || r == 27 {
					return -1
				}
				return r
			}, line)
			if len([]rune(line)) > 100 {
				line = string([]rune(line)[:100])
			}
			lines[i] = line
		}
		s.MascotArt = strings.Join(lines, "\n")
	}
	if s.ContextSwitch.Tokens == 0 {
		s.ContextSwitch.Tokens = DefaultContextTokens
	}
	s.ContextSwitch.Tokens = min(max(s.ContextSwitch.Tokens, MinContextTokens), MaxContextTokens)
	if s.Autostart == nil {
		s.Autostart = map[string]bool{}
	}
	if s.ProcessArgs == nil {
		s.ProcessArgs = map[string]string{}
	}
	for k, v := range s.ProcessArgs {
		if strings.TrimSpace(v) == "" {
			delete(s.ProcessArgs, k)
		}
	}
}

// Store reads and writes settings.json.
type Store struct {
	path string
	mu   sync.Mutex
	cur  Settings
}

// Open loads settings.json; a missing or broken file gives the defaults. A file written by an older
// version is brought up to date: the keys that are new are written (so you can see and edit them) and
// the old "sidebar_sections.mascot" switch, which did the same as "mascot", is folded into it.
func Open(home string) *Store {
	st := &Store{path: filepath.Join(home, "settings.json"), cur: Default()}
	if b, err := os.ReadFile(st.path); err == nil {
		s := Default()
		if json.Unmarshal(b, &s) == nil { // fields missing from the file keep their defaults
			st.cur = s
			if legacyMascotOff(b) {
				st.cur.Mascot = false
			}
			st.cur.Clean()
			if needsRewrite(b) {
				_ = st.write(st.cur)
			}
		}
	}
	st.cur.Clean()
	return st
}

// legacyMascotOff: the file has the old switch "sidebar_sections": {"mascot": false}.
func legacyMascotOff(b []byte) bool {
	var v struct {
		Sections struct {
			Mascot *bool `json:"mascot"`
		} `json:"sidebar_sections"`
	}
	return json.Unmarshal(b, &v) == nil && v.Sections.Mascot != nil && !*v.Sections.Mascot
}

// needsRewrite: the file lacks a key that this version has, or still has the old mascot switch.
func needsRewrite(b []byte) bool {
	var top map[string]json.RawMessage
	if json.Unmarshal(b, &top) != nil {
		return false
	}
	for _, k := range []string{"mascot_name", "context_switch"} {
		if _, ok := top[k]; !ok {
			return true
		}
	}
	var sec map[string]json.RawMessage
	if raw, ok := top["sidebar_sections"]; ok && json.Unmarshal(raw, &sec) == nil {
		if _, old := sec["mascot"]; old {
			return true
		}
	}
	return false
}

// write saves s to settings.json.
func (st *Store) write(s Settings) error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(st.path, b, 0o600)
}

func (st *Store) Get() Settings {
	st.mu.Lock()
	defer st.mu.Unlock()
	return copyOf(st.cur)
}

// Set replaces the settings and saves them.
func (st *Store) Set(s Settings) (Settings, error) {
	s.Clean()
	st.mu.Lock()
	defer st.mu.Unlock()
	st.cur = copyOf(s)
	return copyOf(s), st.write(s)
}

func copyOf(s Settings) Settings {
	out := s
	out.Autostart = map[string]bool{}
	for k, v := range s.Autostart {
		out.Autostart[k] = v
	}
	out.ProcessArgs = map[string]string{}
	for k, v := range s.ProcessArgs {
		out.ProcessArgs[k] = v
	}
	return out
}
