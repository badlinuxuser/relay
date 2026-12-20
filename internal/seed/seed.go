// Package seed writes the base skills, prompts and tools of Relay to files in the Relay folder, so
// that the user (or a model the user asks) can read and change them. Relay then uses the files.
//
// The rules are the ones of any default file:
//   - a file that an older version made and the new one does not have is removed if still unchanged;
//   - a file that is missing is made;
//   - a file that the user changed is never touched again;
//   - a file that is still as Relay made it is updated when a new version of Relay has a better one;
//   - a non-mascot file that the user deleted is not made again;
//   - missing bundled mascot files are restored, so an incomplete built-in pack cannot persist.
//
// What was written is remembered in <home>/seed.json (a checksum of each file as Relay wrote it).
package seed

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"relay/internal/mascot"
	"relay/internal/ultra"
)

// File is one default file; Rel is its path in the Relay folder with "/" as the separator.
type File struct {
	Rel  string
	Data []byte
}

// Defaults lists every file that Relay seeds: the built-in skills, the prompts of Ultra-Coding and the
// base mascots (mascots/).
// No tools are written as files: Relay's own tools are program code.
func Defaults(builtinSkills fs.FS) []File {
	files := []File{
		{"prompts/ultra-leader.md", []byte(ultra.DefaultLeaderPrompt + "\n")},
		{"prompts/ultra-member.md", []byte(ultra.DefaultMemberPrompt + "\n")},
	}
	for _, f := range mascot.Defaults() {
		files = append(files, File{f.Rel, f.Data})
	}
	if builtinSkills != nil {
		_ = fs.WalkDir(builtinSkills, ".", func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if b, err := fs.ReadFile(builtinSkills, p); err == nil {
				files = append(files, File{"skills/" + p, b})
			}
			return nil
		})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Rel < files[j].Rel })
	return files
}

type manifest struct {
	Files map[string]string `json:"files"` // path -> checksum of the file as Relay wrote it
}

func sum(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// Result says what Run did.
type Result struct {
	Created, Updated, Removed []string
}

// Run seeds home. It never fails on one file: it returns the first error after trying the others.
func Run(home string, builtinSkills fs.FS) (Result, error) {
	return RunFiles(home, Defaults(builtinSkills))
}

// RunFiles is Run for a given list of files.
func RunFiles(home string, files []File) (Result, error) {
	var res Result
	var firstErr error
	mpath := filepath.Join(home, "seed.json")
	m := manifest{Files: map[string]string{}}
	if b, err := os.ReadFile(mpath); err == nil {
		_ = json.Unmarshal(b, &m)
		if m.Files == nil {
			m.Files = map[string]string{}
		}
	}
	changed := false
	fail := func(err error) {
		if firstErr == nil {
			firstErr = err
		}
	}
	for _, f := range files {
		dest := filepath.Join(home, filepath.FromSlash(f.Rel))
		want := sum(f.Data)
		cur, err := os.ReadFile(dest)
		switch {
		case os.IsNotExist(err):
			// The bundled mascot packs are part of the installed application, not optional
			// generated examples. Restore a missing frame/metadata file on upgrade even if
			// an older seed manifest recorded it. Otherwise a stale manifest can permanently
			// hide a built-in mascot (notably linux) after a partial install or cleanup.
			if _, seeded := m.Files[f.Rel]; seeded && !strings.HasPrefix(f.Rel, "mascots/") {
				continue // an intentionally deleted non-mascot default stays deleted
			}
			if err := write(dest, f.Data); err != nil {
				fail(err)
				continue
			}
			m.Files[f.Rel], changed = want, true
			res.Created = append(res.Created, f.Rel)
		case err != nil:
			fail(err)
		default:
			have := sum(cur)
			switch {
			case have == want:
				if m.Files[f.Rel] != want {
					m.Files[f.Rel], changed = want, true
				}
			case m.Files[f.Rel] == have: // still as Relay wrote it, and Relay has a newer one
				if err := write(dest, f.Data); err != nil {
					fail(err)
					continue
				}
				m.Files[f.Rel], changed = want, true
				res.Updated = append(res.Updated, f.Rel)
			}
			// otherwise the user changed it: leave it
		}
	}
	// Files that an older Relay wrote and this one does not have any more (the example tools, the
	// suggestions prompt) are removed when the user has not changed them; a changed one is kept.
	current := map[string]bool{}
	for _, f := range files {
		current[f.Rel] = true
	}
	for rel, was := range m.Files {
		if current[rel] {
			continue
		}
		dest := filepath.Join(home, filepath.FromSlash(rel))
		if cur, err := os.ReadFile(dest); err == nil && sum(cur) == was {
			if os.Remove(dest) == nil {
				res.Removed = append(res.Removed, rel)
				_ = os.Remove(filepath.Dir(dest)) // only succeeds when the folder is empty
			}
		}
		delete(m.Files, rel)
		changed = true
	}
	if changed {
		b, _ := json.MarshalIndent(m, "", "  ")
		if err := os.WriteFile(mpath, b, 0o600); err != nil {
			fail(err)
		}
	}
	return res, firstErr
}

func write(dest string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dest, data, 0o644)
}
