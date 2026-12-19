package attribution

import (
	"fmt"

	"golang.org/x/tools/go/packages"
)

// LoadResolver builds a Resolver from the dependency graph of patterns, so
// every package reachable from the application is placed in its module
// and version. Replace directives are honoured: the replacing module's
// path and version are recorded.
func LoadResolver(dir string, patterns, buildFlags []string) (*Resolver, error) {
	if len(patterns) == 0 {
		patterns = []string{"."}
	}
	cfg := &packages.Config{
		Mode:       packages.NeedName | packages.NeedImports | packages.NeedDeps | packages.NeedModule,
		Dir:        dir,
		BuildFlags: buildFlags,
	}
	roots, err := packages.Load(cfg, patterns...)
	if err != nil {
		return nil, fmt.Errorf("resolve %v: %w", patterns, err)
	}
	r := &Resolver{Packages: map[string]Module{}, Std: map[string]bool{}, MainModules: map[string]bool{}}
	for _, p := range roots {
		for _, e := range p.Errors {
			return nil, fmt.Errorf("resolve %v: %s: %s", patterns, p.PkgPath, e)
		}
		if p.Module != nil {
			r.MainModules[p.Module.Path] = true
		}
	}
	seen := map[string]bool{}
	var walk func(p *packages.Package)
	walk = func(p *packages.Package) {
		if seen[p.PkgPath] {
			return
		}
		seen[p.PkgPath] = true
		switch {
		case p.Module == nil:
			r.Std[p.PkgPath] = true
		default:
			m := p.Module
			if m.Replace != nil {
				m = m.Replace
			}
			r.Packages[p.PkgPath] = Module{Path: p.Module.Path, Version: m.Version}
		}
		for _, imp := range p.Imports {
			walk(imp)
		}
	}
	for _, p := range roots {
		walk(p)
	}
	return r, nil
}
