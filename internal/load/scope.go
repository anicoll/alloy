package load

import (
	"fmt"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"
)

// Package classes used by scopes and reports.
const (
	OriginApplication = "application"
	OriginStdlib      = "stdlib"
	OriginThirdParty  = "third_party"
)

// ScopeMode selects how far analysis extends from the root packages.
type ScopeMode string

// Scope modes. Application is the default and the only mode that existed
// before dependency analysis: root packages plus the rest of their module.
const (
	ScopeApplication  ScopeMode = "application"
	ScopeDependencies ScopeMode = "dependencies" // application + third-party modules, not the standard library
	ScopeAll          ScopeMode = "all"          // everything reachable, including the standard library
)

// Scope is the configurable extent of an analysis. Analysis grows
// incrementally: Include adds named packages to any mode, so an expensive
// dependency graph can be investigated one package at a time.
type Scope struct {
	Mode ScopeMode
	// Include adds packages to the scope: an import path, or a prefix
	// ending in "/..." that matches the path and everything below it.
	Include []string
	// MaxFunctions bounds the number of functions analysed; once it is
	// reached the remaining reachable functions are left out and reported
	// as widened to unknown rather than analysed. Zero means unbounded.
	MaxFunctions int
}

// ParseScopeMode validates a -scope flag value; "" means application.
func ParseScopeMode(s string) (ScopeMode, error) {
	switch m := ScopeMode(s); m {
	case "":
		return ScopeApplication, nil
	case ScopeApplication, ScopeDependencies, ScopeAll:
		return m, nil
	}
	return "", fmt.Errorf("unknown scope %q (want application, dependencies or all)", s)
}

// Origin says where a package comes from.
type Origin struct {
	Path    string
	Module  string // "" for the standard library
	Version string
	Class   string // OriginApplication, OriginStdlib or OriginThirdParty
}

// Allows reports whether code in a package of the given origin is inside
// the scope. The root packages are always allowed.
func (s Scope) Allows(o Origin) bool {
	for _, inc := range s.Include {
		if matchInclude(inc, o.Path) {
			return true
		}
	}
	switch s.Mode {
	case ScopeAll:
		return true
	case ScopeDependencies:
		return o.Class != OriginStdlib
	}
	return o.Class == OriginApplication
}

func matchInclude(pattern, pkg string) bool {
	if base, ok := strings.CutSuffix(pattern, "/..."); ok {
		return pkg == base || strings.HasPrefix(pkg, base+"/")
	}
	return pkg == pattern
}

// ExcludedPackage is a package whose code was reachable by a static call
// but is outside the scope, so its effects were not analysed.
type ExcludedPackage struct {
	Path      string `json:"path"`
	Module    string `json:"module,omitempty"`
	Version   string `json:"module_version,omitempty"`
	Class     string `json:"class"`
	Functions int    `json:"functions"`
}

// ScopeResult records what the scope admitted and what it left out. It is
// filled in when the analysis graph is built.
type ScopeResult struct {
	Mode      ScopeMode         `json:"mode"`
	Include   []string          `json:"include,omitempty"`
	Analysed  int               `json:"analysed_functions"`
	Excluded  []ExcludedPackage `json:"excluded_packages,omitempty"`
	Widened   []ExcludedPackage `json:"widened_to_unknown,omitempty"`
	LimitHit  bool              `json:"function_limit_hit,omitempty"`
	MaxFuncs  int               `json:"max_functions,omitempty"`
	Packages  []string          `json:"analysed_packages,omitempty"`
	byPackage map[string]*ExcludedPackage
}

// NewScopeResult starts a result for s.
func NewScopeResult(s Scope) *ScopeResult {
	mode := s.Mode
	if mode == "" {
		mode = ScopeApplication
	}
	return &ScopeResult{Mode: mode, Include: s.Include, MaxFuncs: s.MaxFunctions, byPackage: map[string]*ExcludedPackage{}}
}

// Exclude records one out-of-scope function reached in pkg. widened marks
// functions skipped because the function limit was reached.
func (r *ScopeResult) Exclude(o Origin, widened bool) {
	key := o.Path
	if widened {
		key = "widened:" + key
	}
	e := r.byPackage[key]
	if e == nil {
		e = &ExcludedPackage{Path: o.Path, Module: o.Module, Version: o.Version, Class: o.Class}
		r.byPackage[key] = e
	}
	e.Functions++
}

// Finish sorts the collected packages for deterministic output.
func (r *ScopeResult) Finish(analysedPkgs map[string]bool) {
	r.Excluded, r.Widened, r.Packages = nil, nil, nil
	for key, e := range r.byPackage {
		if strings.HasPrefix(key, "widened:") {
			r.Widened = append(r.Widened, *e)
		} else {
			r.Excluded = append(r.Excluded, *e)
		}
	}
	for p := range analysedPkgs {
		r.Packages = append(r.Packages, p)
	}
	for _, list := range [][]ExcludedPackage{r.Excluded, r.Widened} {
		sort.Slice(list, func(i, j int) bool { return list[i].Path < list[j].Path })
	}
	sort.Strings(r.Packages)
}

// OriginOf classifies a package by import path. Unknown paths that look
// like standard library (no dot in the first element) are stdlib; other
// unknown paths are third party, so an unclassified package never widens
// the application scope silently.
func (p *Program) OriginOf(pkgPath string) Origin {
	if o, ok := p.Origins[pkgPath]; ok {
		return o
	}
	first, _, _ := strings.Cut(pkgPath, "/")
	if !strings.Contains(first, ".") && pkgPath != p.ModulePath && !strings.HasPrefix(pkgPath, p.ModulePath+"/") {
		return Origin{Path: pkgPath, Class: OriginStdlib}
	}
	return Origin{Path: pkgPath, Class: OriginThirdParty}
}

// PkgFacts is what a summary cache needs to know about a package.
type PkgFacts struct {
	Imports []string // import paths, sorted
	Files   []string // compiled Go source files, sorted
}

// collectOrigins walks the import graph of the roots, recording each
// package's origin and, for the cache, its imports and source files.
func collectOrigins(roots []*packages.Package, mainModules map[string]bool, facts map[string]PkgFacts) map[string]Origin {
	out := map[string]Origin{}
	isRoot := map[*packages.Package]bool{}
	for _, p := range roots {
		isRoot[p] = true
	}
	var walk func(p *packages.Package)
	walk = func(p *packages.Package) {
		if _, done := out[p.PkgPath]; done {
			return
		}
		f := PkgFacts{Files: append([]string(nil), p.CompiledGoFiles...)}
		for path := range p.Imports {
			f.Imports = append(f.Imports, path)
		}
		sort.Strings(f.Imports)
		sort.Strings(f.Files)
		facts[p.PkgPath] = f
		// Without module data (it is only loaded for dependency scopes) the
		// root packages are the application and a path with a dotted first
		// element is not the standard library; only an undotted path is.
		o := Origin{Path: p.PkgPath, Class: OriginStdlib}
		if p.Module == nil {
			first, _, _ := strings.Cut(p.PkgPath, "/")
			switch {
			case isRoot[p]:
				o.Class = OriginApplication
			case strings.Contains(first, "."):
				o.Class = OriginThirdParty
			}
		}
		if m := p.Module; m != nil {
			o.Module, o.Version = m.Path, m.Version
			if m.Replace != nil {
				o.Version = m.Replace.Version
			}
			o.Class = OriginThirdParty
			if mainModules[m.Path] {
				o.Class = OriginApplication
			}
		}
		out[p.PkgPath] = o
		for _, imp := range p.Imports {
			walk(imp)
		}
	}
	for _, p := range roots {
		walk(p)
	}
	return out
}
