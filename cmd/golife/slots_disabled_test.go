package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/ownership"
	"github.com/anicoll/alloy/internal/slotgen"
	"github.com/anicoll/alloy/internal/testexec"
)

// slotPrograms are the programs with slot stores: every defect that review
// found, the controls, and the fixtures of the slot analysis.
func slotPrograms(t *testing.T) []string {
	t.Helper()
	var dirs []string
	for _, glob := range []string{"ownership171/slot_*", "ownership171/order_*", "slot_reuse", "slotgen"} {
		found, err := filepath.Glob(filepath.Join("..", "..", "testdata", filepath.FromSlash(glob)))
		if err != nil || len(found) == 0 {
			t.Fatalf("%s: %v, %d programs", glob, err, len(found))
		}
		dirs = append(dirs, found...)
	}
	return dirs
}

// Issue #171: golife reuse -slots is accepted and rewrites no slot store. Every
// site, and its decision record, says strategy_disabled.
func TestSlotReuseIsSwitchedOff(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	t.Setenv(slotgen.UnsafeEnv, "")
	bin := buildGolife(t)
	for _, dir := range slotPrograms(t) {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			t.Parallel()
			tmp := t.TempDir()
			records := filepath.Join(tmp, "decisions")
			cmd := testexec.Command(bin, "reuse", "-slots", "-format=json", "-decisions="+records, "-out="+filepath.Join(tmp, "out"), "-dir="+dir, "./...")
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			raw, err := cmd.Output()
			if err != nil {
				t.Fatalf("exit status must not change: %v\n%s", err, &stderr)
			}
			if n := strings.Count(stderr.String(), slotgen.StrategyDisabled); n != 1 {
				t.Errorf("want one line about the switch on stderr, got %d:\n%s", n, &stderr)
			}
			var rep reuseOutput
			if err := json.Unmarshal(raw, &rep); err != nil {
				t.Fatal(err)
			}
			if rep.Slots == nil || rep.Slots.State != slotgen.StateDisabled || rep.Slots.Reason != slotgen.StrategyDisabled {
				t.Errorf("the JSON report must say that the strategy is off: %+v", rep.Slots)
			}
			sites := 0
			for _, s := range rep.Sites {
				if s.Kind != "slot" {
					continue
				}
				sites++
				if s.Transformed || !strings.HasPrefix(s.Reason, slotgen.StrategyDisabled+":") || !strings.Contains(s.Reason, "docs/research/171") {
					t.Errorf("%s: transformed %v, reason %q", s.Position, s.Transformed, s.Reason)
				}
			}
			if sites == 0 {
				t.Error("no slot site was reported")
			}
			slotRecordsDisabled(t, records)
			// Another strategy may have rewritten something, never a slot.
			if rep.Overlay == "" {
				return
			}
			files, err := filepath.Glob(filepath.Join(tmp, "out", "_*"))
			if err != nil || len(files) == 0 {
				t.Fatalf("no rewritten file: %v", err)
			}
			for _, f := range files {
				if src, err := os.ReadFile(f); err != nil || strings.Contains(string(src), "alloyOld") {
					t.Errorf("a slot store was rewritten (%v):\n%s", err, src)
				}
			}
			stock, err := goCmd(t, dir, "run", ".")
			if err != nil {
				t.Fatalf("stock: %v\n%s", err, stock)
			}
			if got, err := goCmd(t, dir, "run", "-overlay="+rep.Overlay, "."); err != nil || got != stock {
				t.Errorf("rewritten output %q (%v), stock %q", got, err, stock)
			}
		})
	}
}

func slotRecordsDisabled(t *testing.T, file string) {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	slots := 0
	for line := range bytes.Lines(data) {
		var r ownership.Record
		if err := json.Unmarshal(line, &r); err != nil {
			t.Fatalf("%v: %s", err, line)
		}
		if r.Strategy != ownership.Slots {
			continue
		}
		slots++
		named := false
		for _, b := range r.Blockers {
			named = named || b.Name == slotgen.StrategyDisabled && b.Position == r.SourcePosition
		}
		if r.Decision != "decline" || r.EmittedDiff != "" || !named {
			t.Errorf("the record must decline as %s: %s", slotgen.StrategyDisabled, line)
		}
	}
	if slots == 0 {
		t.Error("no slot record")
	}
}

// The switch concerns slots alone: another strategy in the same run rewrites
// what it rewrites without -slots.
func TestSlotSwitchLeavesOtherStrategies(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	t.Setenv(slotgen.UnsafeEnv, "")
	bin := buildGolife(t)
	dir := fixtureDir("slot_reuse")
	run := func(args ...string) string {
		out := t.TempDir()
		if msg, err := testexec.Command(bin, append([]string{"reuse", "-dir=" + dir, "-out=" + out}, append(args, ".")...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, msg)
		}
		src, err := os.ReadFile(filepath.Join(out, "_0_main.go"))
		if err != nil {
			t.Fatal(err)
		}
		return string(src)
	}
	if with, without := run("-slots"), run(); with != without {
		t.Errorf("-slots changes the rewritten source:\n%s\n---\n%s", with, without)
	}
}

// With the variable set the report says that the result is unsafe, and the
// positive control is rewritten.
func TestUnsafeSlotsAreMarked(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	bin := buildGolife(t)
	run := func(env, cmd string) (string, string) {
		t.Setenv(slotgen.UnsafeEnv, env)
		c := testexec.Command(bin, append(strings.Fields(cmd), "-dir="+fixtureDir("slot_reuse"), ".")...)
		var stderr bytes.Buffer
		c.Stderr = &stderr
		out, err := c.Output()
		if err != nil {
			t.Fatalf("%s: %v\n%s", cmd, err, &stderr)
		}
		return string(out), stderr.String()
	}
	out, errOut := run("1", "reuse -slots -format=json")
	var rep reuseOutput
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatal(err)
	}
	rewritten := 0
	for _, s := range rep.Sites {
		if s.Kind == "slot" && s.Transformed {
			rewritten++
		}
	}
	if rewritten != 1 || rep.Slots == nil || rep.Slots.State != slotgen.StateUnsafe || !strings.Contains(errOut, "UNSAFE") {
		t.Errorf("%d slot stores rewritten, want 1 and a warning: %+v %q", rewritten, rep.Slots, errOut)
	}
	// Only "1" counts.
	for _, env := range []string{"", "0", "true"} {
		if _, errOut := run(env, "reuse -slots"); strings.Contains(errOut, "UNSAFE") || !strings.Contains(errOut, slotgen.StrategyDisabled) {
			t.Errorf("%s=%q: %s", slotgen.UnsafeEnv, env, errOut)
		}
	}
	// Without -slots there is nothing to say.
	if out, errOut := run("1", "reuse"); strings.Contains(out+errOut, "UNSAFE") {
		t.Errorf("%s\n%s", out, errOut)
	}
	if out, _ := run("", "slots"); !strings.Contains(out, slotgen.StrategyDisabled) || !strings.Contains(out, "docs/research/171") {
		t.Errorf("golife slots must say that the strategy is off:\n%s", out)
	}
	if out, _ := run("", "slots -format=json"); !strings.Contains(out, `"state": "disabled"`) {
		t.Errorf("golife slots must say that the strategy is off:\n%s", out)
	}
}
