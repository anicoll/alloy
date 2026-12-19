package region_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/region"
)

func analyse(t *testing.T, fixture string) (*region.Report, map[string][]region.Plan) {
	t.Helper()
	wd, _ := os.Getwd()
	dir := filepath.Join(filepath.Dir(filepath.Dir(wd)), "testdata", fixture)
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	rep := region.Analyse(prog, "test")
	data, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	var back region.Report
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	by := map[string][]region.Plan{}
	for _, p := range back.Regions {
		name := p.Function[strings.LastIndex(p.Function, ".")+1:]
		by[name] = append(by[name], p)
	}
	return &back, by
}

func only(t *testing.T, by map[string][]region.Plan, fn string) region.Plan {
	t.Helper()
	ps := by[fn]
	if len(ps) != 1 {
		t.Fatalf("%s: want exactly one region, got %d", fn, len(ps))
	}
	return ps[0]
}

func declines(p region.Plan, category string) bool {
	for _, d := range p.Declines {
		if d.Category == category {
			return true
		}
	}
	return false
}

func TestAggregateRootsAndOwnedVersusBorrowed(t *testing.T) {
	_, by := analyse(t, "region_agg")
	p := only(t, by, "parse")
	if len(p.Roots) != 1 || len(p.Members) != 3 {
		t.Fatalf("parse should form one document cohort (document, comments array, comment): %+v", p.Members)
	}
	var many int
	for _, m := range p.Members {
		if m.Multiplicity == region.MultiplicityMany {
			many++
		}
	}
	if many != 2 {
		t.Fatalf("the comments array and each comment are created per loop iteration: %d multi-instance members", many)
	}
	if len(p.Borrowed) != 1 || !strings.Contains(p.Borrowed[0].Source, "parameter data") || p.Borrowed[0].Valid != "satisfied" {
		t.Fatalf("doc.Raw borrows the data parameter, which must not be a region member: %+v", p.Borrowed)
	}
	for _, m := range p.Members {
		if strings.Contains(m.Object, "data") {
			t.Fatalf("borrowed storage listed as owned: %+v", m)
		}
	}
	if p.Lifetime.Scope != region.ScopeReturned || p.Properties.OwnershipClosure != region.Proven {
		t.Fatalf("a returned aggregate is closed but leaves its lifetime to callers: %+v", p)
	}
	if len(p.ExternalAliases) != 1 || p.ExternalAliases[0].Kind != region.AliasReturned || p.ExternalAliases[0].Child {
		t.Fatalf("the returned root is the external alias: %+v", p.ExternalAliases)
	}
}

func TestConsumerRegionsInheritProducerMembers(t *testing.T) {
	_, by := analyse(t, "region_agg")
	p := only(t, by, "process")
	if p.Kind != region.KindConsumer || len(p.Producers) != 1 || !strings.Contains(p.Producers[0], ".parse#region") {
		t.Fatalf("process consumes parse's aggregate: %+v", p.Producers)
	}
	if len(p.Members) < 4 {
		t.Fatalf("producer members must appear in the consumer region: %d", len(p.Members))
	}
	if p.Lifetime.Scope != region.ScopeFunction || p.Properties.LifetimeSafety != region.Proven || p.Properties.ReclamationProgress != region.Proven {
		t.Fatalf("process: %+v", p.Properties)
	}
	if p.Properties.Eligibility != region.Declined || !declines(p, region.CatPointerRegion) {
		t.Fatalf("a safe pointer-containing region is declined only for GC compatibility: %+v", p.Declines)
	}
}

func TestPerIterationRegionLifetime(t *testing.T) {
	_, by := analyse(t, "region_agg")
	p := only(t, by, "perIteration")
	if p.Lifetime.Scope != region.ScopeIteration || p.Lifetime.Loop == nil {
		t.Fatalf("a document parsed and dropped each iteration is iteration-scoped: %+v", p.Lifetime)
	}
	if len(p.Releases) != 1 || p.Releases[0].Kind != "iteration_end" || p.Releases[0].Position == "" {
		t.Fatalf("iteration regions need an iteration-end release: %+v", p.Releases)
	}
	if p.Retention == nil {
		t.Fatal("the static retention gap must be reported")
	}
}

func TestLoopCarriedRegionIsNotIterationScoped(t *testing.T) {
	_, by := analyse(t, "region_agg")
	p := only(t, by, "carried")
	if p.Lifetime.Scope != region.ScopeLoopCarried || !declines(p, region.CatLoopCarried) {
		t.Fatalf("a document kept for the next iteration must not be reset per iteration: %+v", p)
	}
	if p.Properties.ReclamationProgress == region.Proven {
		t.Fatalf("no per-iteration reclamation is established: %+v", p.Properties)
	}
}

func TestLocalAndReturnedAggregates(t *testing.T) {
	_, by := analyse(t, "region_agg")
	l := only(t, by, "local")
	if l.Lifetime.Scope != region.ScopeFunction || l.Properties.OwnershipClosure != region.Proven || l.Properties.LifetimeSafety != region.Proven {
		t.Fatalf("local: %+v", l)
	}
	b := only(t, by, "build")
	if b.Lifetime.Scope != region.ScopeReturned || !declines(b, region.CatReturnedFromHere) {
		t.Fatalf("build: %+v", b)
	}
	u := only(t, by, "useTree")
	if u.Lifetime.Scope != region.ScopeFunction || len(u.Producers) != 1 {
		t.Fatalf("useTree: %+v", u)
	}
}

func TestEscapingChildrenPreventReclamation(t *testing.T) {
	_, by := analyse(t, "region_escape")
	for _, fn := range []string{"extractChild", "childToGlobal", "childToMap", "childCaptured", "interior", "subslice", "unjoined", "toInterface"} {
		p := only(t, by, fn)
		if !declines(p, region.CatEscapingChild) {
			t.Errorf("%s: an escaping child must be declined: %+v", fn, p.Declines)
		}
		if p.Properties.OwnershipClosure == region.Proven || p.Properties.Eligibility != region.Declined {
			t.Errorf("%s: closure must not be proven and no transformation allowed: %+v", fn, p.Properties)
		}
		foundChild := false
		for _, a := range p.ExternalAliases {
			if a.Child {
				foundChild = true
			}
		}
		if !foundChild {
			t.Errorf("%s: the escaping child must be listed as an external alias: %+v", fn, p.ExternalAliases)
		}
	}
	// Children shared with a returned map form two roots over one member.
	spans := false
	for _, p := range by["childToLocalMap"] {
		if declines(p, region.CatSpansRegions) {
			spans = true
		}
	}
	if !spans {
		t.Fatal("a child stored in a returned map must make the cohorts overlap")
	}
	if p := only(t, by, "safe"); p.Properties.OwnershipClosure != region.Proven || p.Properties.LifetimeSafety != region.Proven {
		t.Fatalf("positive control: %+v", p.Properties)
	}
}

func TestSafetyAndRetentionAreIndependent(t *testing.T) {
	_, by := analyse(t, "region_escape")
	p := only(t, by, "rootGlobal")
	pr := p.Properties
	if pr.OwnershipClosure != region.Proven || pr.LifetimeSafety != region.Proven {
		t.Fatalf("a region held by a global is memory-safe: %+v", pr)
	}
	if pr.BoundedRetention != region.Unknown || pr.ReclamationProgress != region.Unknown || pr.Eligibility != region.Declined {
		t.Fatalf("but it retains every historical document: %+v", pr)
	}
	if p.Lifetime.Scope != region.ScopeUnbounded || !declines(p, region.CatUnboundedRetain) {
		t.Fatalf("rootGlobal: %+v", p)
	}
}

func TestConcurrentRegionsAreClassifiedConservatively(t *testing.T) {
	_, by := analyse(t, "region_escape")
	p := only(t, by, "joined")
	if !declines(p, region.CatConcurrentAlias) || p.Properties.LifetimeSafety == region.Proven {
		t.Fatalf("a joined fork-join region is not yet proven: %+v", p)
	}
}

func TestCyclesAreCandidatesNotProofs(t *testing.T) {
	_, by := analyse(t, "region_cycles")
	two := only(t, by, "twoCycle")
	if len(two.Cycles) != 1 || len(two.Cycles[0].Sites) != 2 || two.Cycles[0].RuntimeTopology {
		t.Fatalf("local two-node cycle: %+v", two.Cycles)
	}
	if two.Properties.OwnershipClosure != region.Proven || two.Properties.LifetimeSafety != region.Proven {
		t.Fatalf("a local cycle passes the same independent checks: %+v", two.Properties)
	}
	found := false
	for _, o := range two.Obligations {
		if o.Code == "cycle_independent_checks" && o.Status == "satisfied" {
			found = true
		}
	}
	if !found {
		t.Fatalf("cycle plans must record that closure came from the independent checks: %+v", two.Obligations)
	}
	dl := only(t, by, "doublyLinked")
	if len(dl.Cycles) != 1 || !dl.Cycles[0].RuntimeTopology {
		t.Fatalf("a list built in a loop has runtime-dependent topology: %+v", dl.Cycles)
	}
	rc := only(t, by, "returnedCycle")
	if len(rc.Cycles) != 1 || rc.Lifetime.Scope != region.ScopeReturned {
		t.Fatalf("returned cycle: %+v", rc)
	}
	for _, fn := range []string{"cycleWithAlias", "cycleGlobal"} {
		p := only(t, by, fn)
		if len(p.Cycles) != 1 || p.Lifetime.Scope != region.ScopeUnbounded || p.Properties.BoundedRetention != region.Unknown {
			t.Errorf("%s: a cycle reachable from a global must stay unbounded: %+v", fn, p)
		}
	}
	rt := only(t, by, "runtimeTopology")
	if len(rt.Cycles) != 1 || !rt.Cycles[0].RuntimeTopology {
		t.Fatalf("a graph wired from runtime input is a may-cycle: %+v", rt.Cycles)
	}
	for _, p := range by["spanningCycles"] {
		if !declines(p, region.CatSpansRegions) {
			t.Fatalf("a member shared by two cyclic roots must be declined: %+v", p)
		}
	}
	for _, p := range by["spanning"] {
		if !declines(p, region.CatSpansRegions) {
			t.Fatalf("spanning: %+v", p)
		}
	}
}

func TestRestrictedCohortIsEligible(t *testing.T) {
	_, by := analyse(t, "region_cohort")
	var cohort *region.Plan
	for i, p := range by["cohort"] {
		if p.Kind == region.KindCohort {
			cohort = &by["cohort"][i]
		}
	}
	if cohort == nil {
		t.Fatal("three pointer-free buffers sharing an iteration must form a cohort")
	}
	if len(cohort.Roots) != 3 || cohort.Lifetime.Scope != region.ScopeIteration {
		t.Fatalf("cohort: %+v", cohort)
	}
	if cohort.Properties.Eligibility != region.Eligible || cohort.Strategy != "region_reuse" {
		t.Fatalf("pointer-free iteration cohort should be eligible: %+v", cohort.Properties)
	}
	for _, m := range cohort.Members {
		if !m.PointerFree {
			t.Fatalf("restricted subset admits only pointer-free members: %+v", m)
		}
	}
	for _, p := range by["leaky"] {
		if p.Properties.Eligibility != region.Declined {
			t.Fatalf("a cohort with an escaping member must not be eligible: %+v", p)
		}
		if p.Kind == region.KindCohort {
			t.Fatalf("leaky has only one confined buffer: %+v", p)
		}
	}
}

func TestDeterministicOutput(t *testing.T) {
	a, _ := analyse(t, "region_agg")
	b, _ := analyse(t, "region_agg")
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	if string(x) != string(y) {
		t.Fatal("region reports must be deterministic")
	}
}

func TestSlotReplacementIsARetentionHazard(t *testing.T) {
	_, by := analyse(t, "region_cache")
	p := only(t, by, "overwrite")
	pr := p.Properties
	if pr.OwnershipClosure != region.Proven || pr.LifetimeSafety != region.Proven {
		t.Fatalf("a cache-wide region is memory safe: %+v", pr)
	}
	if pr.BoundedRetention != region.Unknown || pr.ReclamationProgress != region.Unknown || pr.Eligibility != region.Declined {
		t.Fatalf("but it would retain every historical value: %+v", pr)
	}
	found := false
	for _, d := range p.Declines {
		if d.Code == "slot_replacement" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the decline must name slot replacement: %+v", p.Declines)
	}
	for _, q := range by["accumulate"] {
		for _, d := range q.Declines {
			if d.Code == "slot_replacement" {
				t.Fatalf("append-only accumulation is not slot replacement: %+v", q.Declines)
			}
		}
	}
}
