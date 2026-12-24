// Package load fixes the world being analysed: toolchain, build tags,
// packages, module versions and SSA. Load failures are never hidden.
package load

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"runtime"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
	"golang.org/x/tools/go/ssa/ssautil"

	"github.com/anicoll/alloy/internal/contract"
)

// Options describes one reproducible analysis run.
type Options struct {
	Dir        string
	Patterns   []string
	BuildFlags []string
	Tests      bool
	// Dependencies builds SSA bodies for every dependency, not just the
	// root packages. Without it imported functions have no bodies and are
	// opaque to the analysis. It makes loading slower.
	Dependencies bool
	// Fault names a wrong fact for the analysis to believe (flow.ParseFault).
	// It is for verification only: results under it are wrong on purpose.
	Fault string
}

// Program is a loaded, SSA-built world ready for flow analysis.
type Program struct {
	Options     Options
	Packages    []*packages.Package // root (matched) packages
	SSA         *ssa.Program
	SSAPackages map[*packages.Package]*ssa.Package
	Roots       []*ssa.Package
	ModulePath  string // module of the first root package, "" if none
	Fingerprint string
	Build       BuildInfo
	// Origins classifies every package reachable from the roots.
	Origins map[string]Origin
	// Facts holds each reachable package's imports and source files; the
	// summary cache derives its keys from them.
	Facts map[string]PkgFacts
	// Scope is the analysis extent; the zero value is the application
	// scope. flow.Build records what it admitted and excluded in
	// ScopeResult.
	Scope       Scope
	ScopeResult *ScopeResult
	// Contracts are the explicit external behavioural assumptions in
	// force; nil means none, so unanalysed callees stay unknown.
	Contracts *contract.Set

	module module // see UnloadedUser
}

// BuildInfo is recorded in every report so a decision can be reproduced.
type BuildInfo struct {
	GoVersion  string    `json:"go_version"`
	GOOS       string    `json:"goos"`
	GOARCH     string    `json:"goarch"`
	Patterns   []string  `json:"patterns"`
	BuildFlags []string  `json:"build_flags,omitempty"`
	Packages   []PkgInfo `json:"packages"`
}

// PkgInfo identifies one matched package.
type PkgInfo struct {
	Path          string `json:"path"`
	Module        string `json:"module,omitempty"`
	ModuleVersion string `json:"module_version,omitempty"`
}

// Load builds the SSA program for patterns in dir. Any package error
// (type errors, missing files, bad build context) is returned, with all
// errors joined, rather than silently analysing a partial program.
func Load(opts Options) (*Program, error) {
	if len(opts.Patterns) == 0 {
		opts.Patterns = []string{"."}
	}
	cfg := &packages.Config{
		Mode:  packages.LoadAllSyntax,
		Dir:   opts.Dir,
		Tests: opts.Tests,
	}
	if len(opts.BuildFlags) > 0 {
		cfg.BuildFlags = opts.BuildFlags
	}
	if opts.Dependencies {
		// Module identity is what separates application from dependency
		// code; it is requested only here so default reports keep their
		// existing fingerprint.
		cfg.Mode |= packages.NeedModule
	}
	pkgs, err := packages.Load(cfg, opts.Patterns...)
	if err != nil {
		return nil, fmt.Errorf("load %v: %w", opts.Patterns, err)
	}
	if len(pkgs) == 0 {
		return nil, fmt.Errorf("load %v: no packages matched", opts.Patterns)
	}
	var errs []string
	for _, p := range pkgs {
		for _, e := range p.Errors {
			errs = append(errs, fmt.Sprintf("%s: %s", p.PkgPath, e))
		}
	}
	if len(errs) > 0 {
		sort.Strings(errs)
		return nil, fmt.Errorf("load %v:\n%s", opts.Patterns, strings.Join(errs, "\n"))
	}

	build := ssautil.Packages
	if opts.Dependencies {
		build = ssautil.AllPackages
	}
	prog, pkgInfo := build(pkgs, ssa.InstantiateGenerics)
	if prog == nil {
		return nil, fmt.Errorf("load %v: ssautil.Packages returned no program", opts.Patterns)
	}
	prog.Build()

	out := &Program{Options: opts, Packages: pkgs, SSA: prog, SSAPackages: map[*packages.Package]*ssa.Package{}, Roots: pkgInfo}
	for i, p := range pkgs {
		if i < len(pkgInfo) && pkgInfo[i] != nil {
			out.SSAPackages[p] = pkgInfo[i]
		}
		if out.ModulePath == "" && p.Module != nil {
			out.ModulePath = p.Module.Path
		}
	}
	mains := map[string]bool{}
	for _, p := range pkgs {
		if p.Module != nil {
			mains[p.Module.Path] = true
		}
	}
	out.Facts = map[string]PkgFacts{}
	out.Origins = collectOrigins(pkgs, mains, out.Facts)
	out.Build = buildInfo(opts, pkgs)
	out.Fingerprint = fingerprint(out.Build)
	return out, nil
}

func buildInfo(opts Options, pkgs []*packages.Package) BuildInfo {
	bi := BuildInfo{
		GoVersion:  runtime.Version(),
		GOOS:       runtime.GOOS,
		GOARCH:     runtime.GOARCH,
		Patterns:   opts.Patterns,
		BuildFlags: opts.BuildFlags,
	}
	for _, p := range pkgs {
		pi := PkgInfo{Path: p.PkgPath}
		if p.Module != nil {
			pi.Module = p.Module.Path
			pi.ModuleVersion = p.Module.Version
		}
		bi.Packages = append(bi.Packages, pi)
	}
	sort.Slice(bi.Packages, func(i, j int) bool { return bi.Packages[i].Path < bi.Packages[j].Path })
	return bi
}

func fingerprint(bi BuildInfo) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "go=%s os=%s arch=%s\n", bi.GoVersion, bi.GOOS, bi.GOARCH)
	fmt.Fprintf(&sb, "patterns=%s flags=%s\n", strings.Join(bi.Patterns, ","), strings.Join(bi.BuildFlags, " "))
	for _, p := range bi.Packages {
		fmt.Fprintf(&sb, "pkg=%s module=%s@%s\n", p.Path, p.Module, p.ModuleVersion)
	}
	sum := sha256.Sum256([]byte(sb.String()))
	return hex.EncodeToString(sum[:])
}

// (Positions are rendered by callers via the SSA program's FileSet.)
