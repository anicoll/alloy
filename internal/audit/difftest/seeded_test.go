package difftest

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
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

// observeCases are the pools whose retaining statements can be forced past
// the analyser by a seeded fault, with the family that holds their target.
var observeCases = []struct {
	profile, target, seed string
	pool                  *stmtPools
}{
	{"bytes", "buf", "-fault-seed=force_buffer", &bytePools},
	{"methodvalues", "buf", "-fault-seed=force_buffer", &methodPools},
	{"reflection", "buf", "-fault-seed=force_buffer", &reflectPools},
	{"generics", "buf", "-fault-seed=force_buffer", &genericPools},
	{"slots", "c.slots[i%4]", "-fault-seed=force_slot", &bytePools},
	{"slots", "c", "-fault-seed=force_slot", &slotPools},
	{"typed", "node", "-typed-seed=force_lifetime", &nodePools},
	{"typedslices", "recs", "-typed-seed=force_lifetime", &recPools},
}

// notObservable are retaining statements a wrong reuse cannot be shown on:
// even seeded, another check declines the site, or the kept value is not the
// reused storage. Everything else must diverge when forced.
var notObservable = map[string]string{
	"slots: fns = append(fns, func() byte { return $X[0] })":                                       "the closure reads whatever the slot holds when it runs, in stock Go too",
	"typed: $X.data = append($X.data, byte(i+3))\n\t\tkept = append(kept, $X.data)":                "the reset clears the data field, so the kept array is never the reused one",
	"typed: $X.data = append($X.data, byte(i+9))\n\t\tkeptV = append(keptV, *$X)":                  "the reset clears the data field, so the kept array is never the reused one",
	"typedslices: $X[1].data = append($X[1].data, byte(i+5))\n\t\tkept = append(kept, $X[1].data)": "the reset clears the data field, so the kept array is never the reused one",

	// The re-entry guard is a second check that no seed bypasses.
	"bytes: ch <- $X":       reentryGuard,
	"bytes: defer read($X)": reentryGuard,
	"bytes: func() {\n\t\t\tdefer func() {\n\t\t\t\tif r := recover(); r != nil {\n\t\t\t\t\tkept = append(kept, r.([]byte))\n\t\t\t\t}\n\t\t\t}()\n\t\t\tpanic($X)\n\t\t}()":            reentryGuard,
	"bytes: wg.Add(1)\n\t\tgo func(p []byte) {\n\t\t\tdefer wg.Done()\n\t\t\t<-gate\n\t\t\ts := 0\n\t\t\tfor _, c := range p {\n\t\t\t\ts += int(c)\n\t\t\t}\n\t\t\tgch <- s\n\t\t}($X)": reentryGuard,
	"methodvalues: apply(acc.hold, $X)":                                                     reentryGuard,
	"methodvalues: defer apply(acc.sum, $X)":                                                reentryGuard,
	"methodvalues: {\n\t\t\tf := (*account).hold\n\t\t\tf(acc, $X)\n\t\t}":                  reentryGuard,
	"methodvalues: {\n\t\t\tf := acc.hold\n\t\t\tf($X)\n\t\t}":                              reentryGuard,
	"reflection: kept = append(kept, reflect.ValueOf($X).Slice(0, 2).Interface().([]byte))": reentryGuard,
	"reflection: read(sink)\n\t\treflect.ValueOf(&sink).Elem().Set(reflect.ValueOf($X))":    reentryGuard,
	"reflection: read(sink)\n\t\tsink = reflect.ValueOf($X).Bytes()":                        reentryGuard,
	"reflection: reflect.ValueOf(keep).Call([]reflect.Value{reflect.ValueOf($X)})":          reentryGuard,
	"reflection: rvs = append(rvs, reflect.ValueOf($X))":                                    reentryGuard,
	"typed: chN <- $X": reentryGuard,
}

const reentryGuard = "the loop is declined by the re-entry guard even when seeded"

// TestRetainingStatementsAreObservable forces the rewrite of each retaining
// statement's target, one statement at a time, and requires the output to
// change. A statement that fails this would let a wrong reuse pass. The same
// program without the seed must not change.
func TestRetainingStatementsAreObservable(t *testing.T) {
	if os.Getenv("ALLOY_DIFFTEST_OBSERVE") == "" {
		t.Skip("set ALLOY_DIFFTEST_OBSERVE (about 100 programs, each with and without the seed)")
	}
	h := &Harness{Golife: golifeBin, Timeout: 10 * time.Second, Reps: 1}
	sem := make(chan struct{}, envInt("ALLOY_DIFFTEST_PAR", 3))
	for _, c := range observeCases {
		for i, st := range c.pool.retain {
			name := fmt.Sprintf("%s/%s/%d", c.profile, strings.Trim(c.target, "[]%4"), i)
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				sem <- struct{}{}
				defer func() { <-sem }()
				prof := FlagProfileByName(c.profile)
				src := (&FlagProgram{Profile: prof, Body: []string{strings.ReplaceAll(st, "$X", c.target)}}).Render()
				if u := h.CheckReuse(context.Background(), filepath.Join(t.TempDir(), "u"), src, prof.Flags); u.Err != "" {
					t.Error(u.Err)
				} else if u.Diverged {
					t.Errorf("DIVERGENCE without a seed: %q: stock %q, rewritten %q", c.profile+": "+st, u.Stock, u.Rewritten)
				}
				r := h.CheckReuse(context.Background(), filepath.Join(t.TempDir(), "p"), src, append(append([]string{}, prof.Flags...), c.seed))
				if r.Err != "" {
					t.Fatal(r.Err)
				}
				forced, declined := false, ""
				for _, s := range r.Sites {
					forced = forced || s.Transformed && s.Holds(c.target)
					if !s.Transformed && s.Holds(c.target) {
						declined = s.Reason
					}
				}
				why, listed := notObservable[c.profile+": "+st]
				switch {
				case listed && why == reentryGuard && forced:
					t.Errorf("listed as declined by the re-entry guard, but it was rewritten: %q", st)
				case r.Diverged && listed:
					t.Errorf("listed as not observable (%s) but it diverges: %q", why, st)
				case !r.Diverged && !listed:
					t.Errorf("forced=%v but the output is unchanged: %q (%s)", forced, c.profile+": "+st, declined)
				}
			})
		}
	}
}

// TestHarmlessSlotStatementsKeepOutput is the other direction: a slot
// statement that is not in the retaining pool reads nothing a Put replaced,
// so the output must not change even when the rewrite is forced. A statement
// that fails this seeded is in the wrong pool.
func TestHarmlessSlotStatementsKeepOutput(t *testing.T) {
	if os.Getenv("ALLOY_DIFFTEST_OBSERVE") == "" {
		t.Skip("set ALLOY_DIFFTEST_OBSERVE (13 programs, each with and without the seed)")
	}
	h := &Harness{Golife: golifeBin, Timeout: 10 * time.Second, Reps: 1}
	sem := make(chan struct{}, envInt("ALLOY_DIFFTEST_PAR", 3))
	prof := FlagProfileByName("slots")
	for i, st := range append(append([]string{}, slotPools.benign...), slotPools.near...) {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			sem <- struct{}{}
			defer func() { <-sem }()
			src := (&FlagProgram{Profile: prof, Body: []string{strings.ReplaceAll(st, "$X", "c")}}).Render()
			for _, seed := range []string{"", "-fault-seed=force_slot"} {
				flags := append([]string{}, prof.Flags...)
				if seed != "" {
					flags = append(flags, seed)
				}
				r := h.CheckReuse(context.Background(), filepath.Join(t.TempDir(), "p"), src, flags)
				switch {
				case r.Err != "":
					t.Errorf("seed %q: %s", seed, r.Err)
				case r.Diverged:
					t.Errorf("seed %q: DIVERGENCE on a harmless statement %q: stock %q, rewritten %q", seed, st, r.Stock, r.Rewritten)
				case seed != "" && r.Transformed == 0:
					t.Errorf("forced, but nothing was rewritten: %q", st)
				}
				t.Logf("seed=%q transformed=%d %q", seed, r.Transformed, st)
			}
		})
	}
}
