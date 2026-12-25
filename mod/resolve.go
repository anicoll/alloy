package mod

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Target is the package that an import names.
type Target struct {
	Module *Module
	Path   string // its full import path
	Dir    string
}

// Unresolved says why an import names no package, and what to do.
type Unresolved struct{ Msg, Help string }

func inDir(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// ModuleOf is the module of the build that holds a directory: the one whose
// directory is the closest above it.
func (p *Project) ModuleOf(dir string) *Module {
	best := p.Main
	for _, m := range p.sorted() {
		if inDir(m.Dir, dir) && (!inDir(best.Dir, dir) || len(m.Dir) > len(best.Dir)) {
			best = m
		}
	}
	return best
}

// Resolve finds the package that the import imp names in a file of module from,
// in the directory dir (absolute). imp is relative or the path of a package of
// a module; std paths aren't asked about.
func (p *Project) Resolve(from *Module, dir, imp string) (Target, *Unresolved) {
	fail := func(help, format string, a ...any) (Target, *Unresolved) {
		return Target{}, &Unresolved{fmt.Sprintf(format, a...), help}
	}
	var m *Module
	var sub string
	if strings.HasPrefix(imp, ".") {
		to := filepath.Join(dir, filepath.FromSlash(imp))
		if !inDir(from.Dir, to) {
			return fail("require the other module, and import it by its full path", "package %q is outside the module %s", imp, from.Path)
		}
		rel, err := filepath.Rel(from.Dir, to)
		if err != nil {
			return fail("", "package %q not found", imp)
		}
		if m = from; rel != "." {
			sub = filepath.ToSlash(rel)
		}
	} else {
		if err := CheckImportPath(imp); err != nil {
			return fail("", "%v", err)
		}
		// The module is the one with the longest path that begins the import.
		best := ""
		consider := func(mp string) {
			if _, ok := within(imp, mp); ok && len(mp) > len(best) {
				best = mp
			}
		}
		consider(from.Path)
		for _, r := range from.File.Require {
			consider(r.Path)
		}
		if best == "" {
			if from != p.Main {
				return fail("its "+FileName+" has to require the module", "package %q not found: %s requires no module that has it", imp, from.Path)
			}
			return fail("run: alloyc get "+imp, "package %q not found: %s requires no module that has it", imp, FileName)
		}
		if m = p.Modules[best]; best == from.Path {
			m = from
		}
		if m == nil {
			return fail("", "package %q not found", imp)
		}
		sub, _ = within(imp, best)
	}
	to := filepath.Join(m.Dir, filepath.FromSlash(sub))
	for d := to; d != m.Dir && inDir(m.Dir, d); d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, FileName)); err == nil {
			return fail("", "package %q is in a module of its own, not in %s", imp, m.Path)
		}
	}
	return Target{Module: m, Path: path.Join(m.Path, sub), Dir: to}, nil
}
