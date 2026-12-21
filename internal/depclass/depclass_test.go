package depclass_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/anicoll/alloy/internal/depclass"
	"github.com/anicoll/alloy/internal/effects"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/load"
)

func classify(t *testing.T, app string, scope load.Scope) []depclass.SiteClass {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(filepath.Dir(filepath.Dir(wd)), "testdata", "xpkg", app)
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}, Dependencies: true})
	if err != nil {
		t.Fatal(err)
	}
	prog.Scope = scope
	g := flow.Build(prog)
	return depclass.Classify(g, effects.ComputeAll(g))
}

func byFunction(sites []depclass.SiteClass, fn string) []depclass.SiteClass {
	var out []depclass.SiteClass
	for _, s := range sites {
		if s.Function == fn {
			out = append(out, s)
		}
	}
	return out
}

var deps = load.Scope{Mode: load.ScopeDependencies}

func TestEachClassHasAWitness(t *testing.T) {
	sites := classify(t, "app_kinds", deps)
	want := map[string]string{
		"example.com/kinds.Fresh":    depclass.CallerTransformable,
		"example.com/kinds.Temp":     depclass.DependencyTransformable,
		"example.com/kinds.Remember": depclass.NonTransformable, // retained in its own package
		"example.com/kinds.Emit":     depclass.ContractDependent,
	}
	for fn, class := range want {
		got := byFunction(sites, fn)
		if len(got) == 0 {
			t.Errorf("no site in %s", fn)
			continue
		}
		for _, s := range got {
			if s.Class != class {
				t.Errorf("%s: class %s (blockers %v), want %s", fn, s.Class, s.Blockers, class)
			}
			if s.Origin != load.OriginThirdParty || s.Module != "example.com/kinds" {
				t.Errorf("%s: origin %s module %q", fn, s.Origin, s.Module)
			}
		}
	}
	for _, s := range byFunction(sites, "example.com/kinds.Grow") {
		if s.Class != depclass.NonTransformable {
			t.Errorf("Grow site classed %s, want non_transformable (append may replace)", s.Class)
		}
	}
}

func TestClassificationIsNotEligibility(t *testing.T) {
	for _, s := range classify(t, "app_kinds", deps) {
		if s.Class == depclass.NonTransformable || s.Class == depclass.ContractDependent || s.Class == depclass.CrossBoundaryLifetime {
			if s.CheckerAccepted {
				t.Errorf("%s (%s) is %s but proven safe", s.ID, s.Function, s.Class)
			}
		}
	}
}

func TestSameAllocationFlipsClassWithTheCallee(t *testing.T) {
	// storage.Build flows into a read-only callee, or into one that publishes it.
	borrow := byFunction(classify(t, "app_borrow", deps), "example.com/storage.Build")
	publish := byFunction(classify(t, "app_publish", deps), "example.com/storage.Build")
	if len(borrow) != 1 || len(publish) != 1 {
		t.Fatalf("sites: borrow=%d publish=%d", len(borrow), len(publish))
	}
	if borrow[0].Class != depclass.CallerTransformable {
		t.Errorf("borrowed: %s (%v), want caller_transformable", borrow[0].Class, borrow[0].Blockers)
	}
	if publish[0].Class != depclass.CrossBoundaryLifetime {
		t.Errorf("published: %s (%v), want cross_boundary_lifetime", publish[0].Class, publish[0].Blockers)
	}
}

func TestApplicationSitesAreNotDependencyOpportunities(t *testing.T) {
	for _, s := range classify(t, "app_kinds", deps) {
		if s.Origin == load.OriginApplication && s.Class != depclass.Application {
			t.Errorf("application site %s classed %s", s.ID, s.Class)
		}
	}
}
