package coverage

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/iterlife"
	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/loopown"
	"github.com/anicoll/alloy/internal/ownership"
	"github.com/anicoll/alloy/internal/reclaim"
)

// Ambiguous bytes take a lifetime class only when every candidate has it with
// the same evidence, and then carry everything any candidate still owes.
func TestSharedClassNeedsTheSameEvidence(t *testing.T) {
	a := ReclamationSite{Primary: ReclaimUniqueOwner, Evidence: EvidenceModelChecked, RetirementBoundary: "release_point", GCClass: "x", Obligations: []string{"p"}}
	b := a
	b.Obligations = []string{"p", "q"}
	if m, ok := sharedClass([]ReclamationSite{a, b}); !ok || m.Primary != ReclaimUniqueOwner || len(m.Obligations) != 2 {
		t.Errorf("same class and evidence: %+v %v", m, ok)
	}
	b.Evidence = EvidenceStatic
	if m, ok := sharedClass([]ReclamationSite{a, b}); ok {
		t.Errorf("mixed evidence credited: %+v", m)
	}
	u := ReclamationSite{Primary: ReclaimUnresolved, Evidence: EvidenceNone, PrimaryBlocker: "x", Blockers: []Blocker{{Code: "x"}}}
	v := ReclamationSite{Primary: ReclaimUnresolved, Evidence: EvidenceNone, PrimaryBlocker: "y", Blockers: []Blocker{{Code: "y"}}}
	if m, ok := sharedClass([]ReclamationSite{u, v}); !ok || m.PrimaryBlocker != "ambiguous_allocation_identity" || len(m.Blockers) != 2 {
		t.Errorf("unresolved for different reasons: %+v %v", m, ok)
	}
}

// Silence is a verdict only for a file golife itself had compiled with -m.
func TestCompilerViewSilenceNeedsACompiledFile(t *testing.T) {
	prog := &load.Program{Options: load.Options{Dir: "/m"}}
	diags := []EscapeDiagnostic{{Path: "/m/main.go", File: "main.go", Line: 3, Col: 1, Message: "can inline f", Kind: EscapeInline}}
	if v := newCompilerView(prog, diags, true); len(v.complete) != 0 {
		t.Errorf("a file outside the loaded packages counts as compiled: %v", v.complete)
	}
}

// A moved variable reported at another position, by line alone, or qualified
// by the package it was inlined from, still counts against every variable of
// its name. Past column 255 no message has a column.
func TestCompilerViewCollectsMovedNames(t *testing.T) {
	diags, err := ParseEscapeDiagnostics(strings.NewReader("./main.go:9:3: moved to heap: x\n./main.go:12: moved to heap: y\n./main.go:14:7: moved to heap: dep.z\n./main.go:15: other text\n./main.go:16: make([]byte, n) escapes to heap\n"))
	if err != nil {
		t.Fatal(err)
	}
	v := newCompilerView(&load.Program{Options: load.Options{Dir: "/m"}}, diags, true)
	if len(diags) != 4 || diags[3].Kind != EscapeHeap || diags[3].Col != 0 || len(v.moved) != 3 || !v.moved["x"] || !v.moved["y"] || !v.moved["z"] {
		t.Errorf("moved %v from %+v", v.moved, diags)
	}
}

// constBlock returns the string constants declared together with name.
func constBlock(t *testing.T, file, name string) []string {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.CONST {
			continue
		}
		var out []string
		found := false
		for _, sp := range g.Specs {
			v := sp.(*ast.ValueSpec)
			for i, n := range v.Names {
				found = found || n.Name == name
				text, err := strconv.Unquote(v.Values[i].(*ast.BasicLit).Value)
				if err != nil {
					t.Fatal(err)
				}
				out = append(out, text)
			}
		}
		if found {
			return out
		}
	}
	t.Fatalf("%s declares no constant %s", file, name)
	return nil
}

// Every blocker name of the shared ownership decision has a cause of its own.
// A new name must be added to sharedBlockerMap, or it would read as a missing
// implementation. The three rules by which a copy loses the reference are in
// the same block and are no blockers.
func TestSharedDecisionBlockersAreMapped(t *testing.T) {
	names := append(constBlock(t, "../ownership/ownership.go", "Returned"), constBlock(t, "../loopown/instances.go", "InstantiationNotAnalysed")...)
	for _, n := range names {
		if n == "string_conversion_copies" || n == "append_source_copied" || n == "loaded_value_is_not_the_storage" {
			continue
		}
		_, shared := sharedBlockerMap[n]
		_, own := blockerMap[n]
		if shared == own {
			t.Errorf("%s: want it in exactly one of blockerMap (%v) and sharedBlockerMap (%v)", n, own, shared)
		}
	}
}

// declinedSite classifies a loop buffer that the iteration analysis accepted
// and the shared decision declined with codes.
func declinedSite(on []string, transformed bool, codes ...string) ReclamationSite {
	s := lifetime.SiteReport{ID: "x", Function: "p.f", Decision: lifetime.DecisionIterationCandidate, ConditionalOn: on,
		Iteration: &iterlife.Verdict{Eligibility: iterlife.Static}}
	p := reclaim.FromSite(s, nil)
	p.Lifetime.Scope = reclaim.ScopeIteration
	p.Strategy, p.Ownership, p.Verification.Static = reclaim.RetainGC, reclaim.OwnedUnknown, reclaim.StaticFailed
	for _, c := range codes {
		p.Declines = append(p.Declines, reclaim.Decline{Code: c})
	}
	a := SiteAttribution{Heap: true, Category: CategoryIteration}
	if transformed {
		a.Category = CategoryTransformed
	}
	return classifyReclamation(s, &p, a, nil, nil, PlacementUnknown)
}

// Whatever the shared decision leaves open, the site has no lifetime, and the
// blocker is the open obligation. Being rewritten elsewhere changes nothing.
func TestSharedDeclineIsNeverALifetime(t *testing.T) {
	check := func(code, blocker, group string, on []string) {
		t.Helper()
		for _, transformed := range []bool{false, true} {
			r := declinedSite(on, transformed, code)
			if r.Primary != ReclaimUnresolved || r.Evidence != EvidenceNone || r.RetirementBoundary != "" || len(r.Opportunities) != 0 || len(r.Assumptions) != 0 {
				t.Errorf("%s transformed=%v: a lifetime is left: %+v", code, transformed, r)
			}
			if len(r.Blockers) != 1 || r.Blockers[0] != (Blocker{Code: blocker, Group: group, Source: code}) || r.PrimaryBlocker != blocker {
				t.Errorf("%s: blockers %+v, want %s (%s)", code, r.Blockers, blocker, group)
			}
			if r.Lifetime != string(reclaim.ScopeUnknown) || !slices.Contains(r.Obligations, ObligationSharedOwnership) {
				t.Errorf("%s: lifetime %q, obligations %v", code, r.Lifetime, r.Obligations)
			}
		}
	}
	contract := []string{"bytes.Equal arg0 [trusted_contract: x]"}
	for _, m := range []map[string][2]string{blockerMap, sharedBlockerMap} {
		for code, want := range m {
			if code != ownership.ExternalContract {
				check(code, want[0], want[1], contract)
			}
		}
	}
	// A contract that nothing names, and an assumption that is no contract.
	check(ownership.ExternalContract, "unverified_contract", GroupAssumption, nil)
	check(assumptionNotAccepted+ownership.IONoRetain, "unverified_contract", GroupAssumption, contract)
	check("a_name_added_later", "model_unsupported", GroupImplementation, contract)
}

// Only a named contract is left open: the lifetime is conditional on it. With
// anything else open as well there is none, and the contract is not the cause
// that comes first.
func TestSharedDeclineOnAContract(t *testing.T) {
	on := []string{"bytes.Equal arg0 [trusted_contract: x]"}
	again := assumptionNotAccepted + ownership.ExternalContract
	r := declinedSite(on, false, ownership.ExternalContract, again)
	if r.Primary != ReclaimConditional || r.Evidence != EvidenceConditional || r.RetirementBoundary != "iteration_end" || len(r.Blockers) != 0 ||
		!slices.Equal(r.Assumptions, []string{"external_contract: " + on[0]}) || !slices.Contains(r.Obligations, ObligationNoRetention) {
		t.Errorf("only the contract is open: %+v", r)
	}
	r = declinedSite(on, false, ownership.ExternalContract, again, loopown.InstantiationNotAnalysed)
	if r.Primary != ReclaimUnresolved || r.PrimaryBlocker != "unknown_interface_target" || len(r.Blockers) != 3 {
		t.Errorf("the contract and an instance: %+v", r)
	}
}

// The trace and the callee summaries report one cause twice. It counts once.
func TestSharedDeclineCountsACauseOnce(t *testing.T) {
	for _, c := range []struct{ open, want []string }{
		{[]string{"store_escape", "store_escape", ownership.CalleeRetains}, []string{"store_escape"}},
		{[]string{ownership.CalleeUnknown, "dynamic_call"}, []string{"dynamic_call"}},
		{[]string{ownership.CalleeRetains}, []string{ownership.CalleeRetains}},
		// no cause inside the callee is named, so the summary's word stays
		{[]string{loopown.InstantiationNotAnalysed, ownership.CalleeRetains, ownership.Returned}, []string{loopown.InstantiationNotAnalysed, ownership.CalleeRetains, ownership.Returned}},
	} {
		var got []string
		for _, b := range declinedSite(nil, false, c.open...).Blockers {
			got = append(got, b.Source)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%v: blockers %v, want %v", c.open, got, c.want)
		}
	}
}
