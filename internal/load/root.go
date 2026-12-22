package load

import (
	"os"
	"path/filepath"
)

// ModuleRoot returns the directory of the nearest go.mod at or above dir
// ("" means the working directory), or "" when there is none.
func ModuleRoot(dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	for {
		if info, err := os.Stat(filepath.Join(abs, "go.mod")); err == nil && !info.IsDir() {
			return abs
		}
		parent := filepath.Dir(abs)
		if parent == abs {
			return ""
		}
		abs = parent
	}
}

// ModuleRoot returns the directory of the module holding the first root
// package. It is found from the source files, not packages.Module, which
// default loads do not request.
func (p *Program) ModuleRoot() string {
	for _, pkg := range p.Packages {
		if len(pkg.GoFiles) > 0 {
			return ModuleRoot(filepath.Dir(pkg.GoFiles[0]))
		}
	}
	return ""
}
