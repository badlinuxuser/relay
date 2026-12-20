package config

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/BurntSushi/toml"
)

// ExampleFile is the name of the documented example kept next to config.toml.
const ExampleFile = "config.example.toml"

// writeExample keeps config.example.toml equal to the example of this version, so there is always an
// up-to-date reference even though config.toml itself is never rewritten behind your back (see
// UpgradeLegacy for the one exception).
func writeExample(home string) {
	path := filepath.Join(home, ExampleFile)
	if old, err := os.ReadFile(path); err == nil && string(old) == ExampleTOML {
		return
	}
	_ = os.WriteFile(path, []byte(ExampleTOML), 0o600)
}

// UpgradeLegacy rewrites a config.toml of the old form, where a mode was a list of models
// ([modes.small] models = [...]). Today a mode is a depth of thinking and the models are default_model and
// fallback; Relay already understood the old file in memory, but the file itself kept showing the old
// scheme. Everything the file defines is kept (providers, models, processes, MCP servers, presets,
// limits); the lists of models of the modes become default_model and fallback. The old file is
// saved next to it as config.toml.bak-<time>; comments of the old file are only in that copy.
// A file of the current form is not touched.
func UpgradeLegacy(path string) (backup string, upgraded bool, err error) {
	var c Config
	md, err := toml.DecodeFile(path, &c)
	if err != nil {
		return "", false, err
	}
	legacy := false
	for _, k := range md.Keys() {
		if len(k) == 3 && k[0] == "modes" && k[2] == "models" {
			legacy = true
			break
		}
	}
	if !legacy {
		return "", false, nil
	}
	c.migrateModels()
	for name, m := range c.Modes {
		if len(m.Models) > 0 {
			m.Models = nil
			c.Modes[name] = m
		}
	}
	for i := range c.Models {
		c.Models[i].Tier = ""
	}
	c.ConfigVersion = 2

	raw, err := os.ReadFile(path)
	if err != nil {
		return "", false, err
	}
	backup = fmt.Sprintf("%s.bak-%s", path, time.Now().Format("20060102-150405"))
	if err := os.WriteFile(backup, raw, 0o600); err != nil {
		return "", false, err
	}
	var buf bytes.Buffer
	buf.WriteString("# Relay configuration, brought up to date from an older version.\n")
	buf.WriteString("# A mode is now how deeply the model thinks; the models are default_model and fallback.\n")
	buf.WriteString("# The old file is " + filepath.Base(backup) + ". " + ExampleFile + " is the documented example of this version.\n")
	buf.WriteString("# Interface preferences (mascot, ...) are in settings.json (the /settings page).\n\n")
	if err := toml.NewEncoder(&buf).Encode(c); err != nil {
		return "", false, err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o600); err != nil {
		return "", false, err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return "", false, err
	}
	return backup, true, nil
}
