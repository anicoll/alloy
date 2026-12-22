package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/slotgen"
	"github.com/anicoll/alloy/internal/testexec"
)

// Issue #171: alloy accepts -slots and proposes no slot store. analyse names
// strategy_disabled for every site of every program that review found, and what
// alloy build makes of them prints what stock Go prints.
func TestSlotReuseIsSwitchedOff(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	t.Setenv(slotgen.UnsafeEnv, "")
	var dirs []string
	for _, glob := range []string{"ownership171/slot_*", "ownership171/order_*", "slot_reuse", "slotgen"} {
		found, err := filepath.Glob(filepath.Join("..", "..", "testdata", filepath.FromSlash(glob)))
		if err != nil || len(found) == 0 {
			t.Fatalf("%s: %v, %d programs", glob, err, len(found))
		}
		dirs = append(dirs, found...)
	}
	buildAlloy(t)
	for _, dir := range dirs {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			t.Parallel()
			out, errOut, code := runAlloy(t, dir, nil, "analyse", "-slots", "-format=json", "./...")
			if code != 0 {
				t.Fatalf("exit %d\n%s", code, errOut)
			}
			if n := strings.Count(errOut, slotgen.StrategyDisabled); n != 1 {
				t.Errorf("want one line about the switch on stderr, got %d:\n%s", n, errOut)
			}
			var rep analyseReport
			if err := json.Unmarshal([]byte(out), &rep); err != nil {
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
				if s.Proposed || !strings.HasPrefix(s.Reason, slotgen.StrategyDisabled+":") {
					t.Errorf("%s: proposed %v, reason %q", s.Position, s.Proposed, s.Reason)
				}
			}
			if sites == 0 {
				t.Error("no slot site was reported")
			}
			for _, f := range rep.Files {
				if strings.Contains(f.Diff, "alloyOld") {
					t.Errorf("a slot store would be rewritten:\n%s", f.Diff)
				}
			}
			// Without a proposed file alloy build is go build.
			if len(rep.Files) == 0 {
				return
			}
			bin := filepath.Join(t.TempDir(), "prog")
			if _, errOut, code := runAlloy(t, dir, nil, "build", "-optimise", "-slots", "-o", bin, "."); code != 0 || !strings.Contains(errOut, slotgen.StrategyDisabled) {
				t.Fatalf("exit %d\n%s", code, errOut)
			}
			got, err := testexec.Command(bin).CombinedOutput()
			if err != nil {
				t.Fatalf("%v\n%s", err, got)
			}
			run := testexec.Command("go", "run", ".")
			run.Dir = dir
			if stock, err := run.Output(); err != nil || string(got) != string(stock) {
				t.Errorf("output %q, stock %q (%v)", got, stock, err)
			}
		})
	}
}

// Every other command says the same, and build and test keep their exit status.
func TestSlotSwitchInEveryCommand(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	t.Setenv(slotgen.UnsafeEnv, "")
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "ownership171", "slot_control"))
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"analyse", "-slots", "./..."},
		{"diff", "-slots", "./..."},
		{"suggest", "-slots", "./..."},
		{"explain", "-slots", "./...", "lib/lib.go:9:11"},
		{"build", "-optimise", "-slots", "-o", filepath.Join(t.TempDir(), "prog"), "."},
		{"test", "-optimise", "-slots", "-count=1", "./..."},
	} {
		out, errOut, code := runAlloy(t, dir, nil, args...)
		if code != 0 || !strings.Contains(errOut, slotgen.StrategyDisabled) || strings.Contains(out, "alloyOld") {
			t.Errorf("alloy %v: exit %d\n%s%s", args, code, out, errOut)
		}
		if reads := args[0] != "build" && args[0] != "test" && args[0] != "diff"; reads && !strings.Contains(out, "declined: "+slotgen.StrategyDisabled) {
			t.Errorf("alloy %s must name the reason at the site:\n%s", args[0], out)
		}
	}
	// For verification the control is still rewritten, and said to be unsafe.
	t.Setenv(slotgen.UnsafeEnv, "1")
	out, errOut, code := runAlloy(t, dir, nil, "analyse", "-slots", "./...")
	if code != 0 || !strings.Contains(out, "alloyOld") || !strings.Contains(errOut, "UNSAFE") {
		t.Errorf("exit %d\n%s%s", code, out, errOut)
	}
}
