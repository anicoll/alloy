package main

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/nativetransform"
	"github.com/anicoll/alloy/internal/testexec"
)

func TestPlanFaultsAreValidWhereTheyActOnly(t *testing.T) {
	for _, tc := range []struct {
		mutate string
		modes  string
	}{
		{"duplicate", "analyser reclaim regions"},
		{"wrong-instance", "analyser reclaim regions"},
		{"stale-generation", "analyser reclaim regions"},
		{"after-call-2", "analyser reclaim regions"},
		{"after-call-0", ""},
		{"drop-alias=main.go:3", "analyser reclaim regions generations slots"},
		{"drop-alias=main.go", ""},
		{"drop_alias=main.go:3", ""},
		{"drop-summary=f", "analyser reclaim regions generations slots"},
		{"drop-summary=", ""},
		{"", "analyser scope reclaim regions generations slots"},
	} {
		for _, mode := range []string{"analyser", "scope", "reclaim", "regions", "generations", "slots", "other"} {
			want := strings.Contains(" "+tc.modes+" ", " "+mode+" ")
			if got := (nativePlan{mode: mode, mutate: tc.mutate}).valid(); got != want {
				t.Errorf("-plan=%s -plan-mutate=%s: valid %v, want %v", mode, tc.mutate, got, want)
			}
			// golife verify plans releases in the mode analyser only.
			want = want && (tc.mutate == "" || mode == "analyser")
			if got := (nativePlan{mode: mode, mutate: tc.mutate}).verifiable(); got != want {
				t.Errorf("golife verify -plan=%s -plan-mutate=%s: accepted %v, want %v", mode, tc.mutate, got, want)
			}
		}
	}
}

// A fault that names nothing in the program is an error of the command: it must
// not look like a fault that no check noticed.
func TestAFaultThatNamesNothingIsAnError(t *testing.T) {
	if testing.Short() {
		t.Skip("builds golife")
	}
	bin := buildGolife(t)
	dir := filepath.Join("..", "..", "testdata", "native_reclaim_ok")
	runs := [][]string{{"verify", "-differential", "-plan-mutate=drop-summary=nobody"}}
	for _, mode := range []string{"reclaim", "regions", "generations", "slots"} {
		for _, seed := range []string{"drop-summary=nobody", "drop-alias=main.go:9999", "after-call-1", "force", "retire"} {
			runs = append(runs, []string{"verify", "-differential", "-plan=" + mode, "-plan-mutate=" + seed})
		}
	}
	for _, args := range append(runs, [][]string{
		{"reuse", "-fault-seed=drop_summary=nobody"},
		{"reuse", "-fault-seed=drop_alias=main.go:9999"},
		{"reuse", "-fault-seed=drop_alias"},
		{"run", "-shadow=native", "-plan=reclaim", "-plan-mutate=drop-summary=nobody"},
		{"run", "-shadow=native", "-plan=scope", "-plan-mutate=duplicate"},
		{"verify", "-differential", "-plan-mutate=drop-alias=main.go"},
	}...) {
		out, err := testexec.Command(bin, append(args, "-dir", dir, ".")...).CombinedOutput()
		if err == nil || !strings.Contains(string(out), "fault") && !strings.Contains(string(out), "nobody") && !strings.Contains(string(out), "plan-mutate") {
			t.Errorf("golife %s: want an error about the fault, got %v:\n%s", strings.Join(args, " "), err, out)
		}
	}
}

// A seed that leaves the plan as it is gives the run without the seed. That is a
// gap and not a clean run, and every report names the seed.
func TestASeedThatChangesNothingIsNotClean(t *testing.T) {
	if testing.Short() {
		t.Skip("builds golife and runs programs")
	}
	bin := buildGolife(t)
	calls := filepath.Join("..", "..", "testdata", "challenge172_calls")
	for _, tc := range []struct {
		dir, pkg, mode, seed string
		changes              bool
	}{
		{calls, "./yx_n_partread_safe", "analyser", "", false},
		{calls, "./yx_n_partread_safe", "analyser", "drop-summary=sum", false},
		{calls, "./yx_n_twice_safe", "reclaim", "drop-summary=fill", false},
		{calls, "./yx_n_twice_safe", "reclaim", "force", false}, // it is planned already
		{calls, "./yx_n_twice_safe", "scope", "before", false},
		{calls, "./yx_n_twice_safe", "reclaim", "early", true},
	} {
		t.Run(tc.mode+" "+tc.seed, func(t *testing.T) {
			t.Parallel()
			args := []string{"run", "-shadow=native", "-dir=" + tc.dir, "-plan=" + tc.mode, "-plan-mutate=" + tc.seed}
			text, _ := testexec.Command(bin, append(slices.Clone(args), tc.pkg)...).CombinedOutput()
			if got := strings.Contains(string(text), "SEEDED PLAN, for verification only: "+tc.seed); got != (tc.seed != "") {
				t.Errorf("names the seed: %v:\n%s", got, text)
			}
			if got := strings.Contains(string(text), nativeCleanText); got != (tc.seed == "") {
				t.Errorf("clean: %v:\n%s", got, text)
			}
			out, _ := testexec.Command(bin, append(args, "-format=json", tc.pkg)...).Output()
			var rep nativeJSON
			if err := json.Unmarshal(out, &rep); err != nil {
				t.Fatalf("%v:\n%s", err, out)
			}
			unchanged := slices.ContainsFunc(rep.Gaps, func(g string) bool { return strings.HasPrefix(g, "the seeded plan "+tc.seed+" ") })
			if rep.Seeded != tc.seed || rep.Complete != (tc.seed == "") && !tc.changes || unchanged != (tc.seed != "" && !tc.changes) || (rep.Violations > 0) != tc.changes {
				t.Errorf("seed %q, complete %v, %d violations, gaps %q", rep.Seeded, rep.Complete, rep.Violations, rep.Gaps)
			}
			if got := len(rep.SeededFunctions); got != strings.Count(tc.seed, "summary") {
				t.Errorf("names %q", rep.SeededFunctions)
			}
		})
	}
	t.Run("verify", func(t *testing.T) {
		t.Parallel()
		args := []string{"verify", "-differential", "-dir=" + calls, "-plan-mutate=drop-summary=sum"}
		text, _ := testexec.Command(bin, append(slices.Clone(args), "./yx_n_partread_safe")...).CombinedOutput()
		for _, want := range []string{"SEEDED PLAN, for verification only: drop-summary=sum, which names 1 function(s): ", "the seeded plan drop-summary=sum adds nothing"} {
			if !strings.Contains(string(text), want) {
				t.Errorf("no %q in:\n%s", want, text)
			}
		}
		out, _ := testexec.Command(bin, append(args, "-format=json", "./yx_n_partread_safe")...).Output()
		var rep verifyOutput
		if err := json.Unmarshal(out, &rep); err != nil {
			t.Fatalf("%v:\n%s", err, out)
		}
		if rep.Seeded != "drop-summary=sum" || len(rep.SeededFunctions) != 1 || rep.Verdict != verdictIncompleteGaps {
			t.Errorf("seed %q %q, verdict %s", rep.Seeded, rep.SeededFunctions, rep.Verdict)
		}
	})
	// golife reuse says it too. Its exit status is that of every other seed: 0.
	for _, tc := range []struct{ seed, pkg, flag, changed string }{
		{"drop_alias=main.go:26", "./yx_b_argsswapped_retain", "", changedNothing},
		{"drop_summary=note", "./yx_g_secondcall_retain", "-growth", changedRecords},
		{"drop_summary=join", "./yx_b_argsswapped_retain", "", changedSites},
	} {
		t.Run("reuse "+tc.seed, func(t *testing.T) {
			t.Parallel()
			args := []string{"reuse", "-dir=" + calls, "-fault-seed=" + tc.seed, tc.pkg}
			if tc.flag != "" {
				args = slices.Insert(args, 1, tc.flag)
			}
			text, err := testexec.Command(bin, args...).Output()
			if err != nil || !strings.Contains(string(text), "SEEDED FAULT, for verification only: "+tc.seed) || !strings.Contains(string(text), changedText[tc.changed]) {
				t.Errorf("%v:\n%s", err, text)
			}
			out, err := testexec.Command(bin, slices.Insert(args, 1, "-format=json")...).Output()
			var rep reuseOutput
			if e := json.Unmarshal(out, &rep); e != nil || err != nil {
				t.Fatalf("%v, %v:\n%s", err, e, out)
			}
			if rep.Seeded == nil || rep.Seeded.Fault != tc.seed || rep.Seeded.Changed != tc.changed {
				t.Errorf("%+v, want %s", rep.Seeded, tc.changed)
			}
		})
	}
}

// Only what a plan claims can be wrong. A reason, a class that the analysis no
// longer knows and a slot that stays are no claims.
func TestThePlanClaims(t *testing.T) {
	r := nativetransform.PlannedRelease{File: "main.go", AllocLine: 3, ReleaseLine: 5, Rule: "x"}
	a := nativetransform.PlannedAppend{File: "main.go", Line: 7, Class: "append_in_place", RetirePrevious: true}
	s := nativetransform.PlannedSlot{File: "main.go", Line: 9, RetirePrevious: true}
	full := releasePlan{releases: []nativetransform.PlannedRelease{r}, appends: []nativetransform.PlannedAppend{a}, slots: []nativetransform.PlannedSlot{s}}.claims()
	r.Rule, a.Class, s.RetirePrevious = "y", "", false
	less := releasePlan{releases: []nativetransform.PlannedRelease{r}, appends: []nativetransform.PlannedAppend{a}, slots: []nativetransform.PlannedSlot{s}}.claims()
	if len(full) != 4 || len(less) != 2 {
		t.Errorf("%d and %d claims, want 4 and 2", len(full), len(less))
	}
	maps.DeleteFunc(less, func(c any, _ bool) bool { return full[c] })
	if len(less) > 0 {
		t.Errorf("the weaker plan claims more: %v", less)
	}
}
