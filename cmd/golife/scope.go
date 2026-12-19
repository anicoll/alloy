package main

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/anicoll/alloy/internal/attribution"
	"github.com/anicoll/alloy/internal/contract"
	"github.com/anicoll/alloy/internal/load"
)

// scopeFlags are the dependency-analysis flags shared by analyse and
// coverage. Without them the analysis scope is the application, exactly as
// before.
type scopeFlags struct {
	mode         *string
	include      *string
	maxFunctions *int
	topAllocPkgs *int
	contracts    *string
}

func bindScopeFlags(fs *flag.FlagSet, defaultMode string) *scopeFlags {
	return &scopeFlags{
		mode:         fs.String("scope", defaultMode, "analysis scope: application, dependencies (third-party modules) or all (including the standard library)"),
		include:      fs.String("include", "", "comma-separated packages to add to the scope (import path, or prefix/... for a subtree)"),
		maxFunctions: fs.Int("max-functions", 0, "stop admitting new functions after N (rest are reported as widened to unknown); 0 = unbounded"),
		contracts:    fs.String("contracts", "", "explicit external contracts: a contract file, or \"builtin\" for the audited summaries and documented io contracts; results that use one are marked conditional"),
		topAllocPkgs: fs.Int("top-allocation-packages", 0, "add the N packages that allocate the most bytes in -profile to the scope"),
	}
}

// active reports whether any flag widened the scope beyond the default.
func (sf *scopeFlags) active() bool {
	return *sf.mode != string(load.ScopeApplication) || *sf.include != "" || *sf.maxFunctions != 0 || *sf.topAllocPkgs != 0 || *sf.contracts != ""
}

// needsDependencies reports whether dependency function bodies are needed.
func (sf *scopeFlags) needsDependencies() bool { return sf.active() }

// apply validates the flags and sets prog.Scope. profilePath is only
// needed for -top-allocation-packages.
func (sf *scopeFlags) apply(prog *load.Program, dir string, patterns, buildFlags []string, profilePath string) error {
	mode, err := load.ParseScopeMode(*sf.mode)
	if err != nil {
		return err
	}
	if *sf.maxFunctions < 0 || *sf.topAllocPkgs < 0 {
		return fmt.Errorf("-max-functions and -top-allocation-packages must not be negative")
	}
	scope := load.Scope{Mode: mode, MaxFunctions: *sf.maxFunctions}
	if *sf.include != "" {
		scope.Include = strings.Split(*sf.include, ",")
	}
	if *sf.topAllocPkgs > 0 {
		if profilePath == "" {
			return fmt.Errorf("-top-allocation-packages needs -profile")
		}
		r, err := attribution.LoadResolver(dir, patterns, buildFlags)
		if err != nil {
			return err
		}
		rep, err := attribution.Build(profilePath, attribution.Options{Resolver: r, GroupBy: []string{attribution.ByPackage}})
		if err != nil {
			return err
		}
		n := 0
		for _, g := range rep.Groups[attribution.ByPackage] {
			if n == *sf.topAllocPkgs {
				break
			}
			if g.Class == attribution.ClassRuntime || g.Class == attribution.ClassCompilerGenerated || g.Class == attribution.ClassUnresolved || g.Class == "" {
				continue
			}
			scope.Include = append(scope.Include, g.Key)
			n++
		}
	}
	prog.Scope = scope
	switch c := *sf.contracts; c {
	case "":
	case "builtin":
		prog.Contracts = contract.Builtin()
	default:
		set, err := contract.Load(c)
		if err != nil {
			return err
		}
		prog.Contracts = set
	}
	return nil
}

// writeScope renders what the scope admitted and left out.
func writeScope(w io.Writer, r *load.ScopeResult) {
	if r == nil {
		return
	}
	fmt.Fprintf(w, "\nscope     %s", r.Mode)
	if len(r.Include) > 0 {
		fmt.Fprintf(w, " + %s", strings.Join(r.Include, ","))
	}
	fmt.Fprintf(w, "  (%d function(s) in %d package(s))\n", r.Analysed, len(r.Packages))
	for _, e := range r.Excluded {
		fmt.Fprintf(w, "excluded  %-8s %s (%d function(s) reached, not analysed)\n", e.Class, e.Path, e.Functions)
	}
	for _, e := range r.Widened {
		fmt.Fprintf(w, "widened   %-8s %s (%d function(s) unknown: -max-functions=%d reached)\n", e.Class, e.Path, e.Functions, r.MaxFuncs)
	}
}

// scopeReport is the scope section of a coverage report: what the scope
// admitted and, with a profile, how much allocation lies outside it.
type scopeReport struct {
	Result     *load.ScopeResult   `json:"result"`
	Allocation *attribution.Report `json:"allocation_by_scope,omitempty"`
}

func newScopeReport(prog *load.Program, sf *scopeFlags, dir string, patterns, buildFlags []string, profilePath string) (*scopeReport, error) {
	out := &scopeReport{Result: prog.ScopeResult}
	if profilePath == "" {
		return out, nil
	}
	r, err := attribution.LoadResolver(dir, patterns, buildFlags)
	if err != nil {
		return nil, err
	}
	analysed := map[string]bool{}
	for _, p := range prog.ScopeResult.Packages {
		analysed[p] = true
	}
	rep, err := attribution.Build(profilePath, attribution.Options{
		Resolver: r,
		GroupBy:  []string{attribution.ByPackage},
		Top:      10,
		InScope: func(pkg string) bool {
			// Profiles name the main package "main".
			return analysed[pkg] || pkg == "main" && prog.Scope.Allows(prog.OriginOf(prog.ModulePath))
		},
	})
	if err != nil {
		return nil, err
	}
	out.Allocation = rep
	return out, nil
}
