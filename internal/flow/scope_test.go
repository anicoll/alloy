package flow_test

import (
	"path/filepath"
	"testing"

	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/load"
)

func scopedProgram(t *testing.T, scope load.Scope) (*load.Program, *flow.Graph) {
	t.Helper()
	prog, err := load.Load(load.Options{Dir: filepath.Join(repoRoot(t), "testdata", "scope_deps", "app"), Patterns: []string{"."}, Dependencies: true})
	if err != nil {
		t.Fatal(err)
	}
	prog.Scope = scope
	return prog, flow.Build(prog)
}

func analysedPackages(prog *load.Program) map[string]bool {
	m := map[string]bool{}
	for _, p := range prog.ScopeResult.Packages {
		m[p] = true
	}
	return m
}

func excludedPackages(prog *load.Program) map[string]load.ExcludedPackage {
	m := map[string]load.ExcludedPackage{}
	for _, e := range prog.ScopeResult.Excluded {
		m[e.Path] = e
	}
	return m
}

func TestApplicationScopeLeavesDependenciesOutAndReportsThem(t *testing.T) {
	prog, g := scopedProgram(t, load.Scope{})
	if got := analysedPackages(prog); len(got) != 1 || !got["example.com/app"] {
		t.Fatalf("analysed = %v, want only the application", got)
	}
	ex := excludedPackages(prog)
	e, ok := ex["example.com/dep"]
	if !ok || e.Class != load.OriginThirdParty || e.Module != "example.com/dep" || e.Functions == 0 {
		t.Fatalf("dep not reported as excluded third-party code: %+v", ex)
	}
	for _, s := range g.AllocSites() {
		if s.Function.Pkg.Pkg.Path() != "example.com/app" {
			t.Errorf("site %s from out-of-scope package", s.ID)
		}
	}
}

func TestDependenciesScopeAdmitsThirdPartyButNotStdlib(t *testing.T) {
	prog, g := scopedProgram(t, load.Scope{Mode: load.ScopeDependencies})
	got := analysedPackages(prog)
	for _, want := range []string{"example.com/app", "example.com/dep", "example.com/dep/inner"} {
		if !got[want] {
			t.Errorf("%s not analysed: %v", want, got)
		}
	}
	if got["strings"] {
		t.Error("stdlib analysed under -scope=dependencies")
	}
	if e, ok := excludedPackages(prog)["strings"]; !ok || e.Class != load.OriginStdlib {
		t.Errorf("strings should be reported as excluded stdlib: %+v", excludedPackages(prog))
	}
	var depSite bool
	for _, s := range g.AllocSites() {
		if s.Function.Pkg.Pkg.Path() == "example.com/dep" {
			depSite = true
		}
	}
	if !depSite {
		t.Error("no allocation site found in the dependency")
	}
}

func TestIncludeAddsOnePackageAndSubtree(t *testing.T) {
	// Scope grows only through in-scope code: inner is reachable solely via
	// dep, so including inner alone admits nothing.
	prog, _ := scopedProgram(t, load.Scope{Include: []string{"example.com/dep/inner"}})
	if got := analysedPackages(prog); got["example.com/dep/inner"] || got["example.com/dep"] {
		t.Errorf("include of an unreachable leaf: analysed = %v", got)
	}
	prog, _ = scopedProgram(t, load.Scope{Include: []string{"example.com/dep"}})
	got := analysedPackages(prog)
	if !got["example.com/dep"] || got["example.com/dep/inner"] {
		t.Errorf("include of dep only: analysed = %v", got)
	}
	if _, ok := excludedPackages(prog)["example.com/dep/inner"]; !ok {
		t.Error("inner should be reported as excluded")
	}
	prog, _ = scopedProgram(t, load.Scope{Include: []string{"example.com/dep/..."}})
	got = analysedPackages(prog)
	if !got["example.com/dep"] || !got["example.com/dep/inner"] {
		t.Errorf("include of the subtree: analysed = %v", got)
	}
}

func TestAllScopeAdmitsStdlib(t *testing.T) {
	prog, _ := scopedProgram(t, load.Scope{Mode: load.ScopeAll})
	if !analysedPackages(prog)["strings"] {
		t.Errorf("strings missing under -scope=all: %v", analysedPackages(prog))
	}
}

func TestFunctionLimitWidensRemainderToUnknown(t *testing.T) {
	prog, _ := scopedProgram(t, load.Scope{Mode: load.ScopeAll, MaxFunctions: 3})
	r := prog.ScopeResult
	if !r.LimitHit || len(r.Widened) == 0 {
		t.Fatalf("limit not reported: %+v", r)
	}
	if r.Analysed > 3 && r.Analysed > len(prog.Roots[0].Members) {
		t.Errorf("analysed %d functions with limit 3", r.Analysed)
	}
}
