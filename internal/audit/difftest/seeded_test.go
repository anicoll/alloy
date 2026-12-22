package difftest

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

// seededCase is a program on which one seeded fault must change the output
// while the unseeded rewrite does not (issue #120).
type seededCase struct {
	seed    string // golife reuse -fault-seed or -typed-seed value
	flag    string // "-fault-seed" or "-typed-seed"
	profile string
	body    []string
}

// seededCases cover every transformation flag. The trusted assumptions
// (-trust-io-contract, -trust-decoders) are seeded in internal/reuse, where
// the re-entry proof that declines every such call from the command line can
// be set aside (TestSeededTrustFaultsAreDetected).
var seededCases = []seededCase{
	{"force_buffer", "-fault-seed", "bytes", []string{"gm[i] = buf"}},
	{"force_buffer", "-fault-seed", "bytes", []string{"kept = append(kept, buf)"}},
	{"region_overlap", "-fault-seed", "regions", []string{"read(a)"}},
	{"growth_no_reset", "-fault-seed", "growth", []string{"read(g)"}},
	{"force_slot", "-fault-seed", "slots", []string{"kept = append(kept, c.slots[i%4])"}},
	{"force_lifetime", "-typed-seed", "typed", []string{"keptN = append(keptN, node)"}},
}

// TestSeededFaultsAreDetected runs each seeded fault through the
// differential harness, which compares program output and knows nothing of
// the analyser's reasoning. The unseeded rewrite must keep stock output (or
// decline), and the seeded rewrite must transform and change it.
func TestSeededFaultsAreDetected(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	h := &Harness{Golife: golifeBin, Timeout: 10 * time.Second, Reps: 1}
	for i, c := range seededCases {
		c := c
		t.Run(fmt.Sprintf("%s-%d", c.seed, i), func(t *testing.T) {
			t.Parallel()
			prof := FlagProfileByName(c.profile)
			src := (&FlagProgram{Profile: prof, Body: c.body}).Render()
			root := t.TempDir()
			clean := h.CheckReuse(context.Background(), filepath.Join(root, "clean"), src, prof.Flags)
			if clean.Err != "" || clean.Diverged {
				t.Fatalf("unseeded rewrite: err=%q diverged=%v stock=%q rewritten=%q", clean.Err, clean.Diverged, clean.Stock, clean.Rewritten)
			}
			flags := append(append([]string{}, prof.Flags...), c.flag+"="+c.seed)
			seeded := h.CheckReuse(context.Background(), filepath.Join(root, "seeded"), src, flags)
			if seeded.Err != "" {
				t.Fatalf("seeded rewrite: %s\n%s", seeded.Err, seeded.ToolOut)
			}
			if seeded.Transformed == 0 {
				t.Fatalf("seed %s rewrote nothing, so it tests nothing:\n%s", c.seed, seeded.ToolOut)
			}
			if !seeded.Diverged {
				t.Errorf("seed %s went undetected: output %q is unchanged", c.seed, seeded.Stock)
			}
		})
	}
}

// TestMinimiseKeepsOnlyTheFaultyStatement shows the minimiser at work on a
// real divergence: a seeded fault in a program of four statements, one of
// which matters.
func TestMinimiseKeepsOnlyTheFaultyStatement(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	t.Parallel()
	const culprit = "kept = append(kept, buf)"
	h := &Harness{Golife: golifeBin, Timeout: 10 * time.Second, Reps: 1}
	prog := &FlagProgram{Profile: FlagProfileByName("bytes"), Body: []string{"use(buf[0])", culprit, "fill(buf, i)", "read(buf)"}}
	root, n := t.TempDir(), 0
	diverges := func(src string) bool {
		n++
		r := h.CheckReuse(context.Background(), filepath.Join(root, fmt.Sprint(n)), src, []string{"-fault-seed=force_buffer"})
		if r.Err != "" {
			t.Fatal(r.Err)
		}
		return r.Diverged
	}
	if !diverges(prog.Render()) {
		t.Fatal("the seeded program does not diverge")
	}
	if got := MinimiseFlag(prog, diverges).Body; len(got) != 1 || got[0] != culprit {
		t.Errorf("minimised to %q, want only %q", got, culprit)
	}
}
