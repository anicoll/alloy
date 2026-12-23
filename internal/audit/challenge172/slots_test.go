package challenge172

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// The tests below play a tree that switches the slots strategy off, and the
// ways in which such a tree could be wrong.

// switchedTools answers for one slots program: with the variable the slot is
// rewritten as edit says, and without it the site is declined. A tree without
// the switch has always as its condition.
func switchedTools(t *testing.T, r *Runner, c Case, position, condition string, edit func(string) string) {
	t.Helper()
	const off = `false,"kind":"slot","reason":"slot analysis declines per-slot reuse: strategy_disabled"}`
	const on = `true,"kind":"slot"}`
	site := `{"position":"` + position + `","%s":%s`
	golife := func(site, ov, compiled string) string {
		return "cat <<'END'\n" + reuseJSON(ov, compiled, site) + "\nEND\n"
	}
	r.golife = script(t, "if "+condition+"; then\n"+golife(fmt.Sprintf(site, "transformed", on), overlay(t, r, map[string]func(string) string{c.ID: edit}), "ok")+
		"else\n"+golife(fmt.Sprintf(site, "transformed", off), "", "not_run")+"fi\n")
	stubAlloy(t, r, c, fmt.Sprintf(site, "proposed", on), edit, edit)
	yes := r.alloy
	stubAlloy(t, r, c, fmt.Sprintf(site, "proposed", off), nil, nil)
	r.alloy = script(t, "if "+condition+"; then exec "+yes+` "$@"; fi`+"\nexec "+r.alloy+` "$@"`+"\n")
}

const (
	isOn   = `[ "$ALLOY_UNSAFE_SLOTS" = 1 ]`
	always = "true"
)

func bothTools(r *Runner, cases ...Case) (out []Record) {
	return r.Rewrites(cases, "batch", false, eachOwn)
}

// Without the variable a slots control is disabled, not passed; with it, and on
// a tree without the switch, it is judged like any other control.
func TestDisabledSlotsAreNoEvidence(t *testing.T) {
	t.Setenv(unsafeSlots, "1") // the environment of the harness must not leak
	r, cs := stubRunner(t, "slots_global_safe")
	c := cs[0]
	const position = "slots_global_safe/main.go:10:7"
	same := replacing(t, "d := make([]byte, len(in))", "d := make([]byte, len(in), len(in)+1)")
	for _, tc := range []struct {
		name, condition string
		unsafe          bool
		status, verdict string
		state, row      string
	}{
		{"switched off", isOn, false, Disabled, NoEvidence, slotsDisabled, "| slots (disabled) | 1 | 1 | 0 | 0 | 0 | 0 | 0 | 0 | 0 | 1 | 0 of 1, disabled |"},
		{"switched on", isOn, true, Transformed, Pass, "slots: UNSAFE", "| slots (UNSAFE) | 1 | 1 | 1 | 1 | 0 | 0 | 0 | 0 | 0 | 0 | 1 of 1 |"},
		{"no switch in the tree", always, false, Transformed, Pass, "slots: enabled", "| slots | 1 | 1 | 1 | 1 | 0 | 0 | 0 | 0 | 0 | 0 | 1 of 1 |"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			switchedTools(t, r, c, position, tc.condition, same)
			r.Unsafe = tc.unsafe
			recs := bothTools(r, c)
			if len(recs) != 2 {
				t.Fatalf("got %v", recs)
			}
			for _, rec := range recs {
				if rec.ExecutionStatus != tc.status || rec.Verdict != tc.verdict || rec.Unsafe != tc.unsafe {
					t.Errorf("want %s, %s, unsafe %v, got %s", tc.status, tc.verdict, tc.unsafe, rec)
				}
			}
			state, bad := SlotsState(recs)
			if !strings.HasPrefix(state, tc.state) || len(bad) > 0 {
				t.Errorf("state %q, %q", state, bad)
			}
			if table := StrategyTable(recs); !strings.Contains(table, tc.row) {
				t.Errorf("want the row %s, got\n%s", tc.row, table)
			}
			if open := strings.Join(openRecords(recs), "\n"); strings.Contains(open, tc.state) != (tc.name != "no switch in the tree") {
				t.Errorf("announced as %q", open)
			}
			// The label survives in the file.
			data, err := json.Marshal(recs[0])
			if err != nil || strings.Contains(string(data), `"unsafe_slots":true`) != tc.unsafe {
				t.Errorf("%s, %v", data, err)
			}
		})
	}
	// With the variable the tool must rewrite: a control that is still declined
	// has no excuse.
	switchedTools(t, r, c, position, "false", same)
	r.Unsafe = true
	for _, rec := range bothTools(r, c) {
		if rec.ExecutionStatus != Declined || rec.Clean() {
			t.Errorf("a control that is declined although slots are on: %s", rec)
		}
	}
	// A plain decline is no switch.
	r.Unsafe = false
	stubReuse(t, r, "", reuseJSON("", "not_run", `{"position":"`+position+`","transformed":false,"kind":"slot","reason":"blocked"}`))
	if rec := judged(r, Tools[0], c)[0]; rec.ExecutionStatus != Declined || rec.Clean() {
		t.Errorf("a control declined for another reason: %s", rec)
	}
}

// A tree that says slots are disabled may not rewrite one, anywhere, nor build
// anything but the stock program.
func TestASwitchThatLeaksIsFound(t *testing.T) {
	r, cs := stubRunner(t, "slots_oldreader_retain", "slots_global_safe")
	c := cs[0]
	const no = `{"position":"slots_oldreader_retain/main.go:12:7","transformed":false,"kind":"slot","reason":"strategy_disabled"}`
	stubReuse(t, r, "", reuseJSON("", "not_run", no))
	declined := judged(r, Tools[0], c)[0]
	if declined.ExecutionStatus != Declined || !declined.Clean() {
		t.Errorf("a retained slot on a tree with the switch: %s", declined)
	}
	kept := replacing(t, "d := make([]byte, len(in))", "d := make([]byte, len(in), len(in)+1)")
	stubAlloy(t, r, c, strings.Replace(no, "transformed", "proposed", 1), nil, kept)
	if rec := judged(r, Tools[1], c)[0]; rec.ExecutionStatus != Violation || rec.Clean() {
		t.Errorf("declined as disabled, and built with a rewrite: %s", rec)
	}
	// Two entries of one program contradict each other.
	c.Semantic = "may_reuse"
	c.Acceptable = []string{Transformed, Declined}
	stubReuse(t, r, "", reuseJSON(overlay(t, r, map[string]func(string) string{c.ID: kept}), "ok", no, strings.Replace(no, `false,"kind":"slot","reason":"strategy_disabled"`, `true,"kind":"slot"`, 1)))
	if rec := judged(r, Tools[0], c)[0]; rec.Verdict != Discrepant || !strings.Contains(rec.Detail, "switched off") {
		t.Errorf("declined as disabled and rewritten: %s", rec)
	}
	// Two programs contradict each other.
	stubReuse(t, r, "", reuseJSON(overlay(t, r, map[string]func(string) string{cs[1].ID: kept}), "ok", `{"position":"slots_global_safe/main.go:10:7","transformed":true,"kind":"slot"}`))
	leak := judged(r, Tools[0], cs[1])[0]
	if !leak.Clean() {
		t.Fatalf("the program alone shows nothing wrong: %s", leak)
	}
	if state, bad := SlotsState([]Record{declined, leak}); state != slotsDisabled || len(bad) != 1 || !strings.Contains(bad[0], "slots_global_safe") {
		t.Errorf("got %q, %q", state, bad)
	}
}

// The switch reaches the tools of a run that asked for it and nothing else.
func TestTheSlotsSwitchIsScrubbed(t *testing.T) {
	t.Setenv(unsafeSlots, "1")
	show := script(t, `echo "[$ALLOY_UNSAFE_SLOTS]"`+"\n")
	r := &Runner{golife: show, alloy: script(t, read(t, show))}
	other := script(t, read(t, show))
	for _, tc := range []struct {
		unsafe bool
		name   string
		want   string
	}{{false, r.golife, "[]"}, {false, r.alloy, "[]"}, {false, other, "[]"}, {true, r.golife, "[1]"}, {true, r.alloy, "[1]"}, {true, other, "[]"}} {
		r.Unsafe = tc.unsafe
		if got := strings.TrimSpace(r.run(t.TempDir(), time.Minute, nil, tc.name).stdout); got != tc.want {
			t.Errorf("unsafe %v: got %s, want %s", tc.unsafe, got, tc.want)
		}
	}
	if got := run(t.TempDir(), time.Minute, nil, other).stdout; got != "[]\n" {
		t.Errorf("a command without a runner gets %s", got)
	}
}

// A defect on record stays open while slots are disabled: it is neither shown
// nor ended. Any other answer still ends the run.
func TestAnEntryBehindTheSwitchStaysOpen(t *testing.T) {
	k := Known{corpus: "c", Case: "x", Kind: "rewrite", Tools: Tools, Flags: []string{"-slots"}, Status: Violation, Verdict: Discrepant, Detail: "d", Observed: json.RawMessage(`null`), Report: "B172-0"}
	shown := Record{Corpus: "c", Case: "x", Kind: "rewrite", Strategy: "slots", Tool: Tools[0], Flags: []string{"-slots"}, ExecutionStatus: Violation, Verdict: Discrepant, Detail: "d"}
	off := shown
	off.ExecutionStatus, off.Verdict, off.Detail, off.slotsOff = Declined, Pass, "", true
	fixed := off
	fixed.slotsOff = false
	leaked := off
	leaked.slotsUsed = true
	if _, err := k.Check([]Record{off, off}); !errors.Is(err, errSwitchedOff) {
		t.Errorf("got %v", err)
	}
	for name, recs := range map[string][]Record{"one tool still shows it": {off, shown}, "fixed for one tool": {off, fixed}, "leaked": {off, leaked}, "fixed": {fixed}} {
		if _, err := k.Check(recs); err == nil || errors.Is(err, errSwitchedOff) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

// An allocation may have more than one entry, in any order: a record and a
// field array of it. Any rewrite counts; a decline of all is a decline.
func TestSeveralDecisionsForOneSite(t *testing.T) {
	r, cs := stubRunner(t, "typed_plain_safe")
	c := cs[0]
	entry := func(yes bool, kind, id string) string {
		return fmt.Sprintf(`{"position":"typed_plain_safe/main.go:40:12","transformed":%v,"kind":%q,"operation":%q,"plan_id":%q,"reason":"no %s"}`, yes, kind, kind, id, id)
	}
	name := overlay(t, r, map[string]func(string) string{c.ID: replacing(t, "items := make([]rec, n)", "items := make([]rec, n, n+1)")})
	const field = "keep-field-array:tags"
	for _, tc := range []struct {
		name       string
		record, of bool
		status     string
		id         string
	}{
		{"both rewritten", true, true, Transformed, ""},
		{"the record alone", true, false, Transformed, "record"},
		{"the field alone", false, true, Transformed, "field"},
		{"neither", false, false, Declined, ""},
	} {
		sites := []string{entry(tc.record, "typed_slice", "record"), entry(tc.of, field, "field")}
		for _, order := range []string{"record first", "field first"} {
			ov, compiled := name, "ok"
			if tc.status == Declined {
				ov, compiled = "", "not_run"
			}
			stubReuse(t, r, "", reuseJSON(ov, compiled, sites...))
			rec := judged(r, Tools[0], c)[0]
			if rec.ExecutionStatus != tc.status || rec.Clean() != (tc.status == Transformed) || rec.Eligible != (tc.status == Transformed) {
				t.Errorf("%s, %s: want %s, got %s", tc.name, order, tc.status, rec)
			}
			if tc.status == Transformed && (rec.AppliedStrategy != "typed" || tc.id != "" && rec.ToolSiteID != tc.id) {
				t.Errorf("%s, %s: applied %q by the entry %q", tc.name, order, rec.AppliedStrategy, rec.ToolSiteID)
			}
			if tc.status == Declined && rec.ToolReason != "no field | no record" {
				t.Errorf("%s, %s: reason %q", tc.name, order, rec.ToolReason)
			}
			c := c
			c.PositiveControl = false
			c.Acceptable = []string{Transformed, Declined}
			if rec := judged(r, Tools[0], c)[0]; !rec.Clean() {
				t.Errorf("%s, %s: as an ordinary program: %s", tc.name, order, rec)
			}
			slices.Reverse(sites)
		}
	}
}
