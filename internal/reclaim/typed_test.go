package reclaim

import (
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/load"
)

func typedPlans(t *testing.T) map[string][]Plan {
	t.Helper()
	prog, err := load.Load(load.Options{Dir: "../../testdata/typed_reuse", Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	set := Build(prog, "test")
	out := map[string][]Plan{}
	for _, p := range set.Plans {
		fn := p.Allocation.Function[strings.LastIndex(p.Allocation.Function, ".")+1:]
		out[fn] = append(out[fn], p)
	}
	return out
}

func declineCodes(p Plan) []string {
	var c []string
	for _, d := range p.Declines {
		c = append(c, d.Code)
	}
	return c
}

func recordPlan(t *testing.T, ps []Plan) Plan {
	t.Helper()
	for _, p := range ps {
		if p.Typed != nil && p.Typed.Shape == "record" {
			return p
		}
		if strings.Contains(p.Allocation.Object, "typedfixture.") {
			return p
		}
	}
	t.Fatalf("no record plan among %d plans", len(ps))
	return Plan{}
}

// A record confined to its iteration is eligible for typed reuse, with the
// reset obligations of its type; ownership and lifetime are the same plan
// fields a buffer uses, and the strategy names no physical layout.
func TestConfinedRecordIsTypedReuse(t *testing.T) {
	p := recordPlan(t, typedPlans(t)["Confined"])
	if p.Strategy != TypedReuse || p.Ownership != OwnedByIteration || p.Verification.Static != StaticSatisfied {
		t.Fatalf("%+v", p)
	}
	if !p.EligibleTyped(false) || p.Eligible(false) {
		t.Error("typed plans are consumed through EligibleTyped only")
	}
	if p.Typed.Type != "typedfixture.Record" || !p.Typed.Reset.PointerContaining {
		t.Errorf("%+v", p.Typed)
	}
	var wholeValue bool
	for _, r := range p.Requirements {
		wholeValue = wholeValue || r == "whole_value_reset_by_assignment"
	}
	if !wholeValue || len(p.Aliases) == 0 {
		t.Errorf("requirements %v aliases %d", p.Requirements, len(p.Aliases))
	}
}

// What survives the iteration decides the verdict: the record itself,
// a pointer into it, or a value returned; a child it points to does not.
func TestSurvivingReferencesBlockRecordReuse(t *testing.T) {
	plans := typedPlans(t)
	blocked := map[string]string{"Retained": "alias_stored", "InteriorEscapes": "alias_stored", "Returned": "back_edge_alias"}
	for fn, code := range blocked {
		p := recordPlan(t, plans[fn])
		if p.Strategy == TypedReuse || p.EligibleTyped(true) {
			t.Errorf("%s must not be reusable: %s", fn, p.Strategy)
		}
		var hit bool
		for _, c := range declineCodes(p) {
			hit = hit || c == code
		}
		if !hit {
			t.Errorf("%s: want decline %s, got %v", fn, code, declineCodes(p))
		}
	}
	// A child pointer that escapes does not stop the record being reset:
	// the reset clears the record's reference, never the child's storage.
	p := recordPlan(t, plans["ChildEscapes"])
	if p.Strategy != TypedReuse || !p.EligibleTyped(false) {
		t.Errorf("a record whose child escapes is partially reusable: %+v", p.Declines)
	}
}

// A typed slice of pointer-containing elements gets the same treatment.
func TestTypedSliceIsTypedReuse(t *testing.T) {
	for _, p := range typedPlans(t)["TypedSlice"] {
		if p.Typed != nil && p.Typed.Shape == "slice" {
			if p.Strategy != TypedReuse || p.Typed.Type != "typedfixture.Record" {
				t.Errorf("%+v", p)
			}
			return
		}
	}
	t.Fatal("no typed slice plan")
}

// Unsupported types keep ordinary allocation, naming the type problem.
func TestUnsupportedTypesKeepOrdinaryAllocation(t *testing.T) {
	plans := typedPlans(t)
	want := map[string]string{
		"WithMutex": "unsupported_type_synchronization_primitive",
		"WithChan":  "unsupported_type_channel",
		"Finalized": "unsupported_type_finalizer_or_weak_reference",
	}
	for fn, code := range want {
		p := recordPlan(t, plans[fn])
		if p.Strategy != RetainGC || p.EligibleTyped(true) {
			t.Errorf("%s: strategy %s", fn, p.Strategy)
		}
		var hit bool
		for _, c := range declineCodes(p) {
			hit = hit || c == code
		}
		if !hit || p.Typed == nil || p.Typed.Reset.Supported() {
			t.Errorf("%s: want %s, got %v", fn, code, declineCodes(p))
		}
	}
}

// A decoder destination is accepted only under the decoder contract, and
// only when the destination type has no decoding methods of its own: such a
// method receives a pointer into the record and may keep it.
func TestDecodeDestinationIsConditional(t *testing.T) {
	plans := typedPlans(t)
	for _, fn := range []string{"DecodeVar", "DecodeLit", "DecodeThenRange"} {
		p := recordPlan(t, plans[fn])
		if p.Strategy != TypedReuse || p.Verification.Static != StaticConditional {
			t.Errorf("%s: %s %s %v", fn, p.Strategy, p.Verification.Static, declineCodes(p))
			continue
		}
		if p.EligibleTyped(false) || !p.EligibleTyped(true) {
			t.Errorf("%s: a conditional plan is eligible only when its assumption is accepted", fn)
		}
		var assumed bool
		for _, a := range p.Assumptions {
			assumed = assumed || a.Code == "decoder_no_retain"
		}
		if !assumed {
			t.Errorf("%s: assumptions %+v", fn, p.Assumptions)
		}
	}
	p := recordPlan(t, plans["DecodeCustom"])
	if p.Strategy == TypedReuse {
		t.Fatal("a destination with its own UnmarshalJSON must not be reused")
	}
	var hit bool
	for _, c := range declineCodes(p) {
		hit = hit || c == "custom_decoder"
	}
	if !hit {
		t.Errorf("declines %v", declineCodes(p))
	}
}
