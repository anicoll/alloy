// Package std embeds the Alloy sources of the prelude and the standard library.
package std

import (
	"embed"
	"path/filepath"
	"runtime"
)

//go:embed *
var FS embed.FS

// Dir is the directory of the std sources that this binary was built from, or
// "" if that is not known, as after go build -trimpath.
func Dir() string {
	_, file, _, ok := runtime.Caller(0)
	if !ok || !filepath.IsAbs(file) {
		return ""
	}
	return filepath.Dir(file)
}
