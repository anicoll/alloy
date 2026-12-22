package reclaim_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/iterlife"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/reclaim"
)

func plans(t *testing.T) map[string]reclaim.Plan {
	t.Helper()
	wd, _ := os.Getwd()
	return plansIn(t, filepath.Join(filepath.Dir(filepath.Dir(wd)), "testdata", "iterlife"))
}

func plansIn(t *testing.T, dir string) map[string]reclaim.Plan {
	t.Helper()
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	set := reclaim.Build(prog, "test")
	// The set must survive a JSON round trip: it is the interchange format.
	data, err := json.Marshal(set)
	if err != nil {
		t.Fatal(err)
	}
	var back reclaim.Set
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	out := map[string]reclaim.Plan{}
	for _, p := range back.Plans {
		if strings.Contains(p.Allocation.Elem, "byte") {
			name := p.Allocation.Function[strings.LastIndex(p.Allocation.Function, ".")+1:]
			out[name] = p
		}
	}
	return out
}

func TestPlansUseAnalyserAllocationIdentity(t *testing.T) {
	p := plans(t)["p_copy"]
	if p.AllocationID == "" || !strings.Contains(p.AllocationID, "p_copy#alloc") || !strings.HasSuffix(p.AllocationID, p.Allocation.Position) {
		t.Fatalf("a plan must carry the analyser's site identity: %+v", p)
	}
	if p.Strategy != reclaim.BufferReuse || p.Ownership != reclaim.OwnedByIteration || p.Lifetime.Scope != reclaim.ScopeIteration || p.Lifetime.Loop == nil {
		t.Fatalf("p_copy should plan iteration-scoped buffer reuse: %+v", p)
	}
	if len(p.Releases) == 0 || p.Releases[0].Kind != "iteration_end" {
		t.Fatalf("a reuse plan needs an iteration-end release: %+v", p.Releases)
	}
	if len(p.Requirements) == 0 {
		t.Fatal("backend requirements must be part of the plan")
	}
	if p.Verification.Native != reclaim.NotRun || p.Verification.Bounded != reclaim.NotRun {
		t.Fatalf("static analysis must not claim native or bounded verification: %+v", p.Verification)
	}
}

func TestConditionalPlansListTheirAssumptions(t *testing.T) {
	// testdata/iterlife has a retaining Writer, so it cannot show this (#121).
	dir := t.TempDir()
	for name, src := range map[string]string{"go.mod": "module conditional\n\ngo 1.21\n", "main.go": `package main

import "io"

func c_writer(w io.Writer, n int) {
	for i := 0; i < n; i++ {
		buf := make([]byte, 8)
		w.Write(buf)
	}
}

func main() { c_writer(io.Discard, 2) }
`} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p := plansIn(t, dir)["c_writer"]
	if p.Strategy != reclaim.BufferReuse || p.Verification.Static != reclaim.StaticConditional || len(p.Assumptions) == 0 {
		t.Fatalf("an io.Writer buffer is conditionally eligible with a named assumption: %+v", p)
	}
	if p.Eligible(false) || !p.Eligible(true) {
		t.Fatal("a conditional plan must be rejected unless the backend opts into assumptions")
	}
	if s := plans(t)["p_copy"]; !s.Eligible(false) {
		t.Fatal("a static plan needs no opt-in")
	}
}

func TestDeclinedPlansKeepOrdinaryAllocationAndCategorise(t *testing.T) {
	want := map[string]string{
		"n_loop_carried":     iterlife.CatLoopCarriedAlias,
		"n_closure":          iterlife.CatConcurrentAlias,
		"n_retaining_callee": iterlife.CatUnknownCallEffect,
		"n_boxed":            iterlife.CatUnresolvedBacking,
		"n_defer":            iterlife.CatUnsupportedControlFlow,
	}
	all := plans(t)
	for fn, cat := range want {
		p := all[fn]
		if p.Strategy != reclaim.RetainGC || p.Eligible(true) {
			t.Errorf("%s must retain ordinary allocation: %+v", fn, p)
		}
		found := false
		for _, d := range p.Declines {
			if d.Category == cat {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: want decline category %s, got %+v", fn, cat, p.Declines)
		}
	}
}
