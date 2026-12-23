package challenge172

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// retiring is on for the run that lists the entries a fix has ended. It checks
// the programs that have an entry, with their own flags and with all strategies
// at once, the positive controls with their own, and nothing else.
func retiring() bool { return os.Getenv("ALLOY_CHALLENGE_RETIRE") != "" }

// TestRetire lists the entries of known_discrepancies.json that the tree no
// longer shows. With ALLOY_CHALLENGE_RETIRE=write it also removes them from the
// challenge directories it reads, and their lines from the pins. It does not fail because of what it finds.
func TestRetire(t *testing.T) {
	mode := os.Getenv("ALLOY_CHALLENGE_RETIRE")
	switch mode {
	case "":
		t.Skip("ALLOY_CHALLENGE_RETIRE is not set")
	case "list", "write":
	default:
		t.Fatalf("ALLOY_CHALLENGE_RETIRE=%q, want list or write", mode)
	}
	all := slices.Concat(rewriteRecords(t), nativeRecords(t), planRecords(t))
	for _, r := range all {
		if strings.HasPrefix(r.Detail, outOfTime) {
			t.Fatalf("%s/%s was %s, so no entry is judged", r.Corpus, r.Case, r.Detail)
		}
	}
	revision, ended, kept := corpora[0].Revision, 0, 0
	var out strings.Builder
	for _, c := range corpora {
		drop := map[int]bool{}
		var gone []Known
		for i, k := range c.known {
			ends, why := k.Retired(all)
			verb := "KEEP  "
			if ends {
				verb, drop[i], gone = "REMOVE", true, append(gone, k)
				ended++
			} else {
				kept++
			}
			fmt.Fprintf(&out, "%s %s/%s, %s, %s, %s: %s\n", verb, c.Corpus, k.Case, k.Kind, filepath.Base(k.Report), strings.Join(k.Tools, " + "), why)
		}
		if mode == "write" && len(drop) > 0 {
			err := RemoveKnown(c.dir, drop)
			if os.Getenv("ALLOY_CHALLENGE_ROOTS") == "" { // the pins are those of the directories beside the harness
				err = errors.Join(err, Unpin(filepath.Join("pins", c.Corpus+".txt"), gone))
			}
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Logf("revision %s: %d entries end, %d stay\n%s", revision, ended, kept, out.String())
}

// An entry ends only where every tool and flag list it names was asked and
// passes.
func TestAnEntryIsRetiredOnlyWhenEveryAnswerPasses(t *testing.T) {
	k := Known{corpus: "c", Case: "x", Kind: "rewrite", Tools: Tools, Flags: []string{"", "-typed"}, Status: Violation, Verdict: Discrepant, Detail: "d", Observed: json.RawMessage(`null`), Report: "B172-0"}
	rec := func(tool, status, verdict, detail string, flags ...string) Record {
		return Record{Corpus: "c", Case: "x", Kind: "rewrite", Strategy: "bytes", Tool: tool, Flags: flags, ExecutionStatus: status, Verdict: verdict, Detail: detail}
	}
	control := func(tool, strategy string) Record {
		return Record{Corpus: "c", Case: "k_" + strategy, Kind: "rewrite", Mode: "batch", Strategy: strategy, AppliedStrategy: strategy, Tool: tool, PositiveControl: true, ExecutionStatus: Transformed, Verdict: Pass}
	}
	run := func(change func([]Record) []Record) []Record {
		var recs []Record
		for _, tool := range Tools {
			recs = append(recs, rec(tool, Declined, Pass, ""), rec(tool, Transformed, Pass, "", "-typed"))
		}
		return change(append(recs, control(Tools[0], "bytes"), control(Tools[1], "bytes")))
	}
	for name, tc := range map[string]struct {
		change func([]Record) []Record
		ends   bool
		why    string
	}{
		"fixed": {func(r []Record) []Record { return r }, true, "passes"},
		"not fixed": {func(r []Record) []Record {
			for i := range r {
				r[i].ExecutionStatus, r[i].Verdict, r[i].Detail = Violation, Discrepant, "d"
			}
			return r
		}, false, "still shown"},
		"one flag list still fails": {func(r []Record) []Record { r[1] = rec(Tools[0], Violation, Discrepant, "d", "-typed"); return r }, false, "by golife reuse -typed: narrow"},
		"another difference":        {func(r []Record) []Record { r[0] = rec(Tools[0], Violation, Discrepant, "e"); return r }, false, "something else now: golife reuse: violation, e"},
		"no evidence":               {func(r []Record) []Record { r[0] = rec(Tools[0], Incomplete, NoEvidence, notMentioned); return r }, false, "something else"},
		"a tool was not asked":      {func(r []Record) []Record { return slices.Delete(r, 3, 4) }, false, "not checked with alloy build -optimise -typed"},
		"nothing was asked":         {func(r []Record) []Record { return nil }, false, "not checked"},
		"the control is declined":   {func(r []Record) []Record { r[4].ExecutionStatus, r[4].Verdict = Declined, NoEvidence; return r }, false, "it passes, but these positive controls of it do not work on this tree: c/k_bytes (golife reuse, declined)"},
		"one of two controls is declined": {func(r []Record) []Record {
			bad := control(Tools[1], "bytes")
			bad.Case, bad.ExecutionStatus, bad.Verdict = "l_bytes", Declined, NoEvidence
			return append(r, bad)
		}, false, "c/l_bytes"},
		"the control is rewritten by another strategy": {func(r []Record) []Record { r[5].AppliedStrategy = "regions"; return r }, false, "c/k_bytes"},
		"no control was asked":                         {func(r []Record) []Record { return r[:4] }, false, "no positive control of bytes"},
		"one tool was asked about no control":          {func(r []Record) []Record { return r[:5] }, false, "no positive control of bytes"},
		"only a control of another strategy":           {func(r []Record) []Record { r[4].Strategy, r[5].Strategy = "growth", "growth"; return r }, false, "no positive control of bytes"},
		"a control that all flags together decline": {func(r []Record) []Record {
			other := control(Tools[0], "bytes")
			other.Mode, other.ExecutionStatus = "all-flags", Declined
			return append(r, other)
		}, true, "passes"},
		"slots are disabled": {func(r []Record) []Record {
			for i := range r {
				r[i].Strategy = "slots"
			}
			r[0].slotsOff = true
			return r
		}, false, "cannot tell"},
		"a program of bytes on a tree without slots": {func(r []Record) []Record {
			return append(r, Record{Corpus: "c", Case: "y", Kind: "rewrite", Strategy: "slots", slotsOff: true, ExecutionStatus: Declined, Verdict: Pass})
		}, true, "passes"},
	} {
		if ends, why := k.Retired(run(tc.change)); ends != tc.ends || !strings.Contains(why, tc.why) {
			t.Errorf("%s: got %v, %q", name, ends, why)
		}
	}
}

// A plan entry needs the control of the plan checks beside those of its strategy,
// and slots that are declined for an ordinary reason end nothing.
func TestAnEntryNeedsTheControlsOfItsKind(t *testing.T) {
	controls := func(strategy, status, verdict string) (out []Record) {
		for _, tool := range Tools {
			out = append(out, Record{Corpus: "c", Case: "k", Kind: "rewrite", Strategy: strategy, AppliedStrategy: strategy, Tool: tool, PositiveControl: true, ExecutionStatus: status, Verdict: verdict})
		}
		return out
	}
	entry := func(kind, tool string) Known {
		return Known{corpus: "c", Case: "x", Kind: kind, Tools: []string{tool}, Flags: []string{""}, Status: Violation, Verdict: Discrepant, Detail: "d", Observed: json.RawMessage(`null`)}
	}
	answer := func(kind, tool, strategy, status string) Record {
		return Record{Corpus: "c", Case: "x", Kind: kind, Strategy: strategy, Tool: tool, ExecutionStatus: status, Verdict: Pass}
	}
	single := Record{Corpus: "c", Case: "single", Kind: "plan", Strategy: "bytes", Tool: "golife analyse", PositiveControl: true, ExecutionStatus: Unchanged, Verdict: Pass}
	lost := single
	lost.ExecutionStatus, lost.Verdict = Declined, NoEvidence
	plan, slot, native := entry("plan", "golife analyse"), entry("rewrite", Tools[0]), entry("native", "golife run")
	for name, tc := range map[string]struct {
		k    Known
		recs []Record
		ends bool
	}{
		"plan":                     {plan, append(controls("bytes", Transformed, Pass), answer("plan", "golife analyse", "bytes", Declined), single), true},
		"plan, its control is not": {plan, append(controls("bytes", Transformed, Pass), answer("plan", "golife analyse", "bytes", Declined), lost), false},
		"plan, nobody asked":       {plan, append(controls("bytes", Transformed, Pass), answer("plan", "golife analyse", "bytes", Declined)), false},
		"slots":                    {slot, append(controls("slots", Transformed, Pass), answer("rewrite", Tools[0], "slots", Declined)), true},
		"slots, all declined":      {slot, append(controls("slots", Declined, NoEvidence), answer("rewrite", Tools[0], "slots", Declined)), false},
		"native, all declined":     {native, append(controls("slots", Declined, NoEvidence), answer("native", "golife run", "slots", Unchanged)), false},
	} {
		if ends, why := tc.k.Retired(tc.recs); ends != tc.ends {
			t.Errorf("%s: got %v, %q", name, ends, why)
		}
	}
}

// Taking entries out leaves the text of the others.
func TestRemovedEntriesLeaveTheOthers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "known_discrepancies.json")
	entry := func(id string) string { return "{\n  \"case\": \"" + id + "\",\n  \"detail\": \"<ø>\"\n }" }
	write := func(ids ...string) {
		var all []string
		for _, id := range ids {
			all = append(all, entry(id))
		}
		if err := os.WriteFile(path, []byte("[\n "+strings.Join(all, ",\n ")+"\n]\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("a", "c")
	want := read(t, path)
	write("a", "b", "c")
	if err := RemoveKnown(dir, map[int]bool{1: true}); err != nil || read(t, path) != want {
		t.Errorf("%v, got\n%s", err, read(t, path))
	}
	if err := RemoveKnown(dir, map[int]bool{2: true}); err == nil {
		t.Error("an entry that is not there")
	}
	if err := RemoveKnown(dir, map[int]bool{0: true, 1: true}); err != nil || read(t, path) != "[]\n" {
		t.Errorf("%v, got\n%s", err, read(t, path))
	}
	if k, err := LoadKnown(dir); err != nil || len(k) != 0 {
		t.Errorf("an empty list: %v, %v", k, err)
	}
}
