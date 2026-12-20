package main

import (
	"path/filepath"

	"relay/internal/config"
	"relay/internal/launcherui"
	"relay/internal/settings"
)

// launcherTheme is the colour of the interface at its start: the mode of new sessions (default_mode of
// settings.json, else of config.toml), because the interface follows the mode.
func launcherTheme() launcherui.Theme {
	home, err := config.Home()
	if err != nil {
		return launcherui.ThemeFor("small")
	}
	st := settings.Open(home).Get()
	mode := st.DefaultMode
	if mode == "" {
		if c, cerr := config.Load(filepath.Join(home, "config.toml")); cerr == nil {
			mode = c.DefaultMode
		}
	}
	return launcherui.ThemeForMascot(mode, st.MascotName)
}
