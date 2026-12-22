package iterlife_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/effects"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/iterlife"
	"github.com/anicoll/alloy/internal/load"
)

func verdicts(t *testing.T, dir string) map[string][]*iterlife.Verdict {
	t.Helper()
	wd, _ := os.Getwd()
	prog, err := load.Load(load.Options{Dir: filepath.Join(filepath.Dir(filepath.Dir(wd)), "testdata", dir), Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	g := flow.Build(prog)
	sums := effects.ComputeAll(g)
	out := map[string][]*iterlife.Verdict{}
	for _, s := range g.AllocSites() {
		if s.Kind != "make_slice" && s.Kind != "alloc" {
			continue
		}
		v := iterlife.Analyse(g, s, sums)
		if v.Eligibility == iterlife.NotApplicable {
			continue
		}
		name := s.Function.Name()
		out[name] = append(out[name], v)
	}
	return out
}

func reasonCodes(v *iterlife.Verdict) string {
	var c []string
	for _, r := range v.Reasons {
		c = append(c, r.Category+":"+r.Code)
	}
	return strings.Join(c, ",")
}

func TestPerIterationEligibility(t *testing.T) {
	vs := verdicts(t, "iterlife")
	want := map[string]struct{ elig, reason string }{
		"p_copy":                {iterlife.Static, ""},
		"p_alias":               {iterlife.Static, ""},
		"p_fullslice":           {iterlife.Static, ""},
		"p_control":             {iterlife.Static, ""},
		"p_merge":               {iterlife.Static, ""},
		"p_element":             {iterlife.Static, ""},
		"p_string":              {iterlife.Static, ""},
		"p_defer_elsewhere":     {iterlife.Static, ""},
		"p_conforming_concrete": {iterlife.Static, ""},
		// badWriter in the fixture keeps the slice, so the io contract is
		// not assumed (#121).
		"c_writer":                 {iterlife.Ineligible, "unverified_contract:contract_violated_in_program"},
		"n_loop_carried":           {iterlife.Ineligible, "loop_carried_alias:back_edge_alias"},
		"n_outlives":               {iterlife.Ineligible, "loop_carried_alias"},
		"n_global":                 {iterlife.Ineligible, "unresolved_backing_storage:alias_stored"},
		"n_append":                 {iterlife.Ineligible, "unresolved_backing_storage"},
		"n_append_spread":          {iterlife.Static, ""},
		"n_closure":                {iterlife.Ineligible, "concurrent_surviving_alias:closure_capture"},
		"n_goroutine":              {iterlife.Ineligible, "concurrent_surviving_alias"},
		"n_go_arg":                 {iterlife.Ineligible, "concurrent_surviving_alias:goroutine_argument"},
		"n_return":                 {iterlife.Ineligible, "unresolved_backing_storage:returned"},
		"n_retaining_callee":       {iterlife.Ineligible, "unknown_call_effect:callee_retains"},
		"n_boxed":                  {iterlife.Ineligible, "unresolved_backing_storage:interface_box"},
		"n_send":                   {iterlife.Ineligible, "concurrent_surviving_alias:channel_send"},
		"n_defer":                  {iterlife.Ineligible, "unsupported_control_flow:deferred_use"},
		"n_stored_alias":           {iterlife.Ineligible, "unresolved_backing_storage:alias_stored"},
		"n_address":                {iterlife.Ineligible, ""},
		"n_nonconforming_concrete": {iterlife.Ineligible, "unknown_call_effect:callee_retains"},
	}
	for fn, w := range want {
		got := vs[fn]
		if len(got) == 0 {
			t.Errorf("%s: no make_slice site analysed", fn)
			continue
		}
		v := got[0]
		if v.Eligibility != w.elig || !strings.Contains(reasonCodes(v), w.reason) {
			t.Errorf("%s: got %s [%s], want %s [%s]", fn, v.Eligibility, reasonCodes(v), w.elig, w.reason)
		}
	}
}

func TestCopyIsModelledAndOverwriteDetected(t *testing.T) {
	v := verdicts(t, "iterlife")["p_copy"][0]
	if len(v.Copies) != 1 || v.Copies[0].Role != "dst" || !v.Copies[0].FullOverwrite {
		t.Fatalf("copy(buffer, message) with make(len(message)) must be a full overwrite: %+v", v.Copies)
	}
	if c := verdicts(t, "iterlife")["p_control"][0]; len(c.Copies) != 1 || c.Copies[0].FullOverwrite {
		t.Fatalf("len(m)+j is not len(src), so the copy is not a proven full overwrite: %+v", c.Copies)
	}
}

func TestBackingStorageAliasesTrackedIndependentlyOfHeaders(t *testing.T) {
	v := verdicts(t, "iterlife")["p_alias"][0]
	kinds := map[string]int{}
	for _, a := range v.Aliases {
		kinds[a.Kind]++
	}
	if kinds["allocation"] != 1 || kinds["header"] != 1 || kinds["reslice"] != 2 {
		t.Fatalf("header and payload must both be tracked as aliases of one allocation: %+v", v.Aliases)
	}
	if f := verdicts(t, "iterlife")["p_fullslice"][0]; func() bool {
		for _, a := range f.Aliases {
			if a.Kind == "full_slice" {
				return false
			}
		}
		return true
	}() {
		t.Fatalf("a full slice expression must be tracked: %+v", f.Aliases)
	}
}

func TestAssumptionsAreExplicitAndConditionalIsNotStatic(t *testing.T) {
	v := trustVerdicts(t, "", map[string]string{"main.go": `package main

import "io"

type counter struct{ n int }

func (c *counter) Write(p []byte) (int, error) { c.n += len(p); return len(p), nil }

// forward hands the slice on; the next Write is checked in its own right.
type forward struct{ w io.Writer }

func (f forward) Write(p []byte) (int, error) { return f.w.Write(p) }

func c_writer(w io.Writer, n int) {
	for i := 0; i < n; i++ {
		buf := make([]byte, 8)
		w.Write(buf)
	}
}

func main() { c_writer(forward{&counter{}}, 2) }
`})["c_writer"]
	if v == nil || v.Eligibility != iterlife.Conditional || len(v.Assumptions) == 0 || v.Assumptions[0].Code != "io_no_retain" || v.Assumptions[0].Source == "" {
		t.Fatalf("an io.Writer call must be conditional on a named, sourced assumption: %+v", v)
	}
	for _, o := range v.Obligations {
		if o.Code == "no_retention_by_callee" && o.Status != iterlife.Assumed {
			t.Fatalf("retention obligation must be 'assumed', not satisfied: %+v", o)
		}
	}
	if s := verdicts(t, "iterlife")["p_conforming_concrete"][0]; len(s.Assumptions) != 0 {
		t.Fatalf("a concrete, analysable Write needs no assumption: %+v", s.Assumptions)
	}
}
