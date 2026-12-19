package effects_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/effects"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/summary"
)

// describe loads one testdata/xpkg app with the given scope and returns the
// function summaries by name.
func describe(t *testing.T, app string, scope load.Scope) (map[string]effects.FuncReport, *load.Program) {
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
	out := map[string]effects.FuncReport{}
	for _, r := range effects.Describe(g, effects.ComputeAll(g)) {
		out[r.Function] = r
	}
	return out, prog
}

var deps = load.Scope{Mode: load.ScopeDependencies}

func must(t *testing.T, fns map[string]effects.FuncReport, name string) effects.FuncReport {
	t.Helper()
	r, ok := fns[name]
	if !ok {
		var have []string
		for k := range fns {
			have = append(have, k)
		}
		t.Fatalf("no summary for %s; have %s", name, strings.Join(have, ", "))
	}
	return r
}

func TestFreshReturnAndAliasReturnAreDistinguishedAcrossPackages(t *testing.T) {
	fns, _ := describe(t, "app_alias", deps)
	build := must(t, fns, "example.com/storage.Build")
	if build.Class != load.OriginThirdParty || build.Evidence != summary.EvidenceInferredStatic || build.Results[0].Ownership != effects.OwnerFresh {
		t.Errorf("Build = %+v, want an inferred fresh result from a dependency", build)
	}
	first := must(t, fns, "example.com/storage.First")
	if r := first.Results[0]; r.Ownership != effects.OwnerAlias || len(r.AliasOf) != 1 || r.AliasOf[0] != 0 {
		t.Errorf("First result = %+v, want alias of param 0", r)
	}
}

func TestBorrowedParameterIsReadNotRetained(t *testing.T) {
	fns, _ := describe(t, "app_borrow", deps)
	c := must(t, fns, "example.com/processor_ok.Consume")
	p := c.Params[0]
	if !c.Known || !p.Read || p.Retained || p.Written || p.GlobalPublished || p.Spawned {
		t.Errorf("Consume param = %+v known=%v, want a pure read", p, c.Known)
	}
}

func TestPublishingCalleeRetainsAcrossThePackageBoundary(t *testing.T) {
	fns, _ := describe(t, "app_publish", deps)
	p := must(t, fns, "example.com/processor_retain.Consume").Params[0]
	if !p.Retained || !p.GlobalPublished {
		t.Errorf("Consume param = %+v, want retained + global publication", p)
	}
}

func TestRecursiveGroupIsConservative(t *testing.T) {
	fns, _ := describe(t, "app_recursive", deps)
	r := must(t, fns, "example.com/processor_retain.Recurse")
	if r.Known || !r.Params[0].Retained {
		t.Errorf("Recurse known=%v param=%+v, want incomplete and retained", r.Known, r.Params[0])
	}
}

func TestTupleMethodAndGenericShapes(t *testing.T) {
	fns, _ := describe(t, "app_shapes", deps)
	split := must(t, fns, "example.com/storage.Split")
	for i, r := range split.Results {
		if r.Ownership != effects.OwnerAlias || r.AliasOf[0] != 0 {
			t.Errorf("Split result %d = %+v, want alias of param 0", i, r)
		}
	}
	pair := must(t, fns, "example.com/storage.Pair")
	if pair.Results[0].Ownership != effects.OwnerFresh {
		t.Errorf("Pair result 0 = %+v, want fresh", pair.Results[0])
	}
	if pair.Results[1].Ownership == effects.OwnerFresh {
		t.Errorf("Pair result 1 (error) claimed fresh: %+v", pair.Results[1])
	}
	if r := must(t, fns, "example.com/storage.Clone[byte]").Results[0]; r.Ownership != effects.OwnerAlias {
		t.Errorf("generic Clone[byte] result = %+v, want alias", r)
	}
	if r := must(t, fns, "(*example.com/storage.Holder).Bytes").Results[0]; r.Ownership != effects.OwnerAlias {
		t.Errorf("method Bytes result = %+v, want alias of the receiver", r)
	}
	put := must(t, fns, "(*example.com/storage.Holder).Put")
	if p := put.Params[1]; !p.Retained || !p.StoredIntoParam {
		t.Errorf("Put arg = %+v, want retained, stored through the receiver", p)
	}
}

func TestOpenInterfaceTargetSetIsUnknownNotInferredSafe(t *testing.T) {
	fns, _ := describe(t, "app_shapes", deps)
	emit := must(t, fns, "example.com/processor_ok.Emit")
	if emit.Known || !emit.Params[1].Retained {
		t.Errorf("Emit known=%v b=%+v, want incomplete with the argument retained", emit.Known, emit.Params[1])
	}
}

func TestOutOfScopeDependenciesHaveNoSummaryAndAreReported(t *testing.T) {
	fns, prog := describe(t, "app_borrow", load.Scope{})
	if _, ok := fns["example.com/processor_ok.Consume"]; ok {
		t.Error("application scope produced a summary for a dependency function")
	}
	var seen bool
	for _, e := range prog.ScopeResult.Excluded {
		seen = seen || e.Path == "example.com/processor_ok"
	}
	if !seen {
		t.Errorf("excluded dependency not reported: %+v", prog.ScopeResult.Excluded)
	}
}
