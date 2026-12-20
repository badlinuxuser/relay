package mascot

import (
	"embed"
	"io/fs"
	"strings"
)

// The base mascots that Relay writes to <home>/mascots/ on the first start (see internal/seed). They
// are ordinary files: change them, delete them, or put your own next to them.
//
//go:embed builtin
var builtinFS embed.FS

// File is one default file; Rel is its path in the Relay folder with "/" as the separator.
type File struct {
	Rel  string
	Data []byte
}

// Defaults lists the files of the base mascots.
func Defaults() []File {
	var out []File
	_ = fs.WalkDir(builtinFS, "builtin", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		b, rerr := builtinFS.ReadFile(p)
		if rerr != nil {
			return nil
		}
		out = append(out, File{Rel: DirName + "/" + strings.TrimPrefix(p, "builtin/"), Data: b})
		return nil
	})
	return out
}
