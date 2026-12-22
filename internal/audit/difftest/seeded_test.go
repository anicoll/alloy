package difftest

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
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
	{"no_zero", "-fault-seed", "bytes", []string{"for k := 0; k < 3; k++ {\n\t\t\td := make([]byte, len(buf))\n\t\t\tread(d)\n\t\t\td[0] = byte(k + 1)\n\t\t}"}},
	{"no_zero", "-fault-seed", "regions", []string{"read(a)"}},
	{"force_slot", "-fault-seed", "slots", []string{"kept = append(kept, c.slots[i%4])"}},
	{"force_growth", "-fault-seed", "growth", []string{"kept = append(kept, g)"}},
	{"force_growth", "-fault-seed", "growth", []string{"gm[i] = z"}},
	{"force_region", "-fault-seed", "regions", []string{"kept = append(kept, a[1:])"}},
	{"force_region", "-fault-seed", "regions", []string{"ptrs = append(ptrs, &b[1])"}},
	{"force_fields", "-fault-seed", "typed", []string{"val.data = append(val.data, byte(i+4), byte(i+5))\n\t\tkept = append(kept, val.data[1:])"}},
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
			if !seeded.Diverged || seeded.TimedOut {
				t.Errorf("seed %s went undetected: stock %q, rewritten %q", c.seed, seeded.Stock, seeded.Rewritten)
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
		return r.Diverged && !r.TimedOut
	}
	if !diverges(prog.Render()) {
		t.Fatal("the seeded program does not diverge")
	}
	if got := MinimiseFlag(prog, diverges).Body; len(got) != 1 || got[0] != culprit {
		t.Errorf("minimised to %q, want only %q", got, culprit)
	}
}

// observeCase is a pool whose retaining statements are forced past the
// analyser by seeded faults, with the family that holds their target.
// TestObserveCasesCoverEveryStatement keeps the list complete.
type observeCase struct {
	profile, target string
	seeds           []string
	pool            *stmtPools
}

func (c observeCase) name() string {
	n := c.profile + "/" + strings.TrimSuffix(c.target, "[i%4]")
	for _, s := range c.seeds {
		n += "/" + s[strings.Index(s, "=")+1:]
	}
	if c.pool == FlagProfileByName(c.profile).Must {
		n += "/feature"
	}
	if c.pool == &combinedShapePools {
		n += "/shapes"
	}
	if c.fixed() {
		n += "/fixed"
	}
	return n
}

// fixed reports whether the pool is one no seed draws from.
func (c observeCase) fixed() bool {
	return slices.ContainsFunc(fixedShapes, func(f fixedShape) bool { return f.pools == c.pool })
}

var (
	forceBuffer   = []string{"-fault-seed=force_buffer"}
	forceSlot     = []string{"-fault-seed=force_slot"}
	forceGrowth   = []string{"-fault-seed=force_growth"}
	forceRegion   = []string{"-fault-seed=force_region"}
	forceLifetime = []string{"-typed-seed=force_lifetime"}
	// Keeping a field's array takes two wrong decisions when the analyser
	// also declines the record.
	forceFields = []string{"-typed-seed=force_lifetime", "-fault-seed=force_fields"}
)

var observeCases = []observeCase{
	{"bytes", "buf", forceBuffer, &bytesFamilyPools},
	{"methodvalues", "buf", forceBuffer, &methodFamilyPools},
	{"methodvalues", "buf", forceBuffer, &bytePools},
	{"reflection", "buf", forceBuffer, &reflectFamilyPools},
	{"reflection", "buf", forceBuffer, &bytePools},
	{"generics", "buf", forceBuffer, &genericFamilyPools},
	{"generics", "buf", forceBuffer, &bytePools},
	{"growth", "g", forceGrowth, &growthFamilyPools},
	{"growth", "z", forceGrowth, &emptyPools},
	{"regions", "a", forceRegion, &regionFamilyPools},
	{"regions", "b", forceRegion, &bytePools},
	{"slots", "c.slots[i%4]", forceSlot, &bytePools},
	{"slots", "c", forceSlot, &slotPools},
	{"typed", "node", forceLifetime, &nodeFamilyPools},
	{"typed", "val", forceFields, &valFamilyPools},
	// The rule that rejects a field, with nothing else in its way.
	{"typed", "val", forceLifetime, &valFamilyPools},
	{"typedslices", "recs", forceLifetime, &recPools},
	{"combined", "buf", forceRegion, &bytePools},
	{"combined", "buf", forceRegion, &combinedShapePools},
	{"combined", "g", forceGrowth, &bytePools},
	{"combined", "a", forceRegion, &bytePools},
	{"combined", "b", forceRegion, &bytePools},
	{"combined", "node", forceLifetime, &nodePools},
	{"combined", "val", forceFields, &nodeFieldPools},
	{"combined", "recs", forceLifetime, &recPools},
	{"combinedslots", "buf", forceRegion, &bytePools},
	{"combinedslots", "c.slots[i%4]", forceSlot, &bytePools},
	{"combinedslots", "c", forceSlot, &slotPools},
	// The fixed shapes. Those that golife declines for another reason than a
	// //line directive keep nothing and are not here.
	{"bytes", "buf", forceBuffer, &linePoolsB},
	{"growth", "g", forceGrowth, &linePoolsG},
	{"regions", "a", forceRegion, &linePoolsR},
	{"typed", "node", forceLifetime, &linePoolsT},
	{"combined", "buf", forceRegion, &linePoolsC},
	{"slots", "c", forceSlot, &linePoolsS},
	{"combinedslots", "c", forceSlot, &linePoolsS},
}

// seedsFor returns the faults that show the statement: the case's, or, for a
// statement with storage of its own, the ones of the pass that rewrites it.
func seedsFor(c observeCase, st string) []string {
	switch own := storageOf(st, ""); {
	case own == "zeroR":
		return []string{"-typed-seed=no_buffer_clear"}
	case strings.HasPrefix(own, "zero"):
		return []string{"-fault-seed=no_zero"}
	case own == "ownV", own == "ownT", strings.Contains(st, "lineCopyT{"):
		// Unless the case is about the record's fields.
		if c.target != "val" {
			return forceLifetime
		}
	}
	return c.seeds
}

// A retaining statement on which a wrong reuse cannot be shown has one of
// these reasons, and the test checks that the reason holds.
const (
	reentryGuard = "the loop is declined by the re-entry guard even when seeded"
	liveSlotRead = "the closure reads whatever the slot holds when it runs, in stock Go too"
	freshField   = "the rewrite resets the data field without keeping its array, so the kept array is never the reused one"
	lineFile     = "golife declines every file with a //line directive, a check no seed bypasses"
)

// reentryStatements make the re-entry guard decline the loop, a second check
// that no seed bypasses. The slot rewrite does not hoist storage out of a
// loop, so the guard does not apply to it. The loop over ownK calls a method of
// its type argument, which is a dynamic call too.
var reentryStatements = map[string]bool{
	"ch <- $X":       true,
	"defer read($X)": true,
	gatedGo:          true,
	"func() {\n\t\t\tdefer func() {\n\t\t\t\tif r := recover(); r != nil {\n\t\t\t\t\tkept = append(kept, r.([]byte))\n\t\t\t\t}\n\t\t\t}()\n\t\t\tpanic($X)\n\t\t}()": true,
	"apply(acc.hold, $X)":                                                       true,
	"defer apply(acc.sum, $X)":                                                  true,
	"{\n\t\t\tf := (*account).hold\n\t\t\tf(acc, $X)\n\t\t}":                    true,
	"{\n\t\t\tf := acc.hold\n\t\t\tf($X)\n\t\t}":                                true,
	"kept = append(kept, reflect.ValueOf($X).Slice(0, 2).Interface().([]byte))": true,
	"read(sink)\n\t\treflect.ValueOf(&sink).Elem().Set(reflect.ValueOf($X))":    true,
	"read(sink)\n\t\tsink = reflect.ValueOf($X).Bytes()":                        true,
	"reflect.ValueOf(keep).Call([]reflect.Value{reflect.ValueOf($X)})":          true,
	"rvs = append(rvs, reflect.ValueOf($X))":                                    true,
	"chN <- $X":                                                                 true,
}

// notObservable returns why a wrong reuse cannot be shown on the statement,
// or "" when it must diverge.
func notObservable(c observeCase, st string) string {
	slot := strings.HasPrefix(c.target, "c")
	switch {
	case c.fixed():
		return lineFile
	case slot && st == "fns = append(fns, func() byte { return $X[0] })":
		return liveSlotRead
	case !slot && (reentryStatements[st] || storageOf(st, "") == "ownK"):
		return reentryGuard
	case len(c.seeds) == 1 && c.seeds[0] == forceLifetime[0] && (strings.Contains(st, ".data") || strings.Contains(st, "holdN(")):
		return freshField
	}
	return ""
}

// observeCount describes the observability corpus: its programs, and those
// whose reuse cannot be shown, by reason.
func observeCount() string {
	n, why := 0, map[string]int{}
	for _, c := range observeCases {
		for _, st := range c.pool.retain {
			n++
			if r := notObservable(c, st); r != "" {
				why[r]++
			}
		}
	}
	return fmt.Sprintf("%d programs, of which %d re-entry guard, %d fresh field, %d live slot, %d line directive", n, why[reentryGuard], why[freshField], why[liveSlotRead], why[lineFile])
}

// TestObserveCasesCoverEveryStatement requires an observeCase for every pool
// of retaining statements, drawn from or fixed.
func TestObserveCasesCoverEveryStatement(t *testing.T) {
	type key struct {
		profile, target string
		pool            *stmtPools
	}
	have := map[key]bool{}
	for _, c := range observeCases {
		have[key{c.profile, c.target, c.pool}] = true
	}
	for _, p := range FlagProfiles {
		for _, tg := range append(drawnTargets(p), fixedTargets(p)...) {
			if len(tg.pools.retain) > 0 && !have[key{p.Name, tg.Expr, tg.pools}] {
				t.Errorf("%s: a pool of retaining statements on %s is not in observeCases", p.Name, tg.Expr)
			}
		}
	}
	t.Log(observeCount())
}

// keptFields returns the retained fields of the variable's typed site.
func keptFields(t *testing.T, report, name string) []string {
	t.Helper()
	var rep struct {
		Sites []struct {
			Var    string   `json:"var"`
			Fields []string `json:"retained_fields"`
		} `json:"sites"`
	}
	if err := json.Unmarshal([]byte(report), &rep); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, s := range rep.Sites {
		if s.Var == name {
			out = append(out, s.Fields...)
		}
	}
	return out
}

// observeVars is the default frame with the fewest iterations the generator
// uses: a reference that shows with these shows with more.
var observeVars = func() frameVars {
	v := defaultVars
	v.Iters = 5
	return v
}()

// TestRetainingStatementsAreObservable forces the rewrite of each retaining
// statement's target, one statement at a time, and requires the output to
// change. A statement that fails this would let a wrong reuse pass. The same
// program without the seed must not change. ALLOY_DIFFTEST_OBSERVE_PROFILES
// names a comma-separated subset of the families.
func TestRetainingStatementsAreObservable(t *testing.T) {
	if os.Getenv("ALLOY_DIFFTEST_OBSERVE") == "" {
		t.Skipf("set ALLOY_DIFFTEST_OBSERVE (%s; each runs with and without the seed)", observeCount())
	}
	only := map[string]bool{}
	for _, p := range strings.Split(os.Getenv("ALLOY_DIFFTEST_OBSERVE_PROFILES"), ",") {
		if p != "" && FlagProfileByName(p) == nil {
			t.Fatalf("unknown flag profile %q", p)
		}
		only[p] = true
	}
	h := &Harness{Golife: golifeBin, Timeout: 10 * time.Second, Reps: 1}
	sem := make(chan struct{}, envInt("ALLOY_DIFFTEST_PAR", 3))
	for _, c := range observeCases {
		if !only[""] && !only[c.profile] {
			continue
		}
		for i, st := range c.pool.retain {
			t.Run(fmt.Sprintf("%s/%d", c.name(), i), func(t *testing.T) {
				t.Parallel()
				sem <- struct{}{}
				defer func() { <-sem }()
				prof := FlagProfileByName(c.profile)
				src := (&FlagProgram{Profile: prof, Vars: observeVars, Body: []string{strings.ReplaceAll(st, "$X", c.target)}}).Render()
				storage := storageOf(st, c.target)
				if u := h.CheckReuse(context.Background(), filepath.Join(t.TempDir(), "u"), src, prof.Flags); u.Err != "" {
					t.Error(u.Err)
				} else if u.Diverged {
					t.Errorf("DIVERGENCE without a seed: %q: stock %q, rewritten %q", c.profile+": "+st, u.Stock, u.Rewritten)
				}
				r := h.CheckReuse(context.Background(), filepath.Join(t.TempDir(), "p"), src, append(append([]string{}, prof.Flags...), seedsFor(c, st)...))
				if r.Err != "" {
					t.Fatal(r.Err)
				}
				if r.TimedOut {
					t.Fatalf("the forced rewrite timed out, which shows no change of output: %q", st)
				}
				forced, declined := false, ""
				for _, s := range r.Sites {
					if !s.Holds(storage) {
						continue
					}
					if s.Transformed {
						forced = true
					} else {
						declined += s.Reason + "; "
					}
				}
				why := notObservable(c, st)
				switch {
				case why != "" && r.Diverged:
					t.Errorf("listed as not observable (%s) but it diverges: %q", why, st)
				case why == reentryGuard && (forced || !strings.Contains(declined, "retained_across_unproven_call: ")):
					t.Errorf("listed as declined by the re-entry guard, but forced=%v, declined for %q: %q", forced, declined, st)
				case why == lineFile && (forced || !strings.Contains(declined, "line_directive")):
					t.Errorf("listed as declined for its //line directive, but forced=%v, declined for %q: %q", forced, declined, st)
				case why == liveSlotRead && !forced:
					t.Errorf("listed as not observable (%s), but it was not rewritten (%s): %q", why, declined, st)
				case why == freshField && (!forced || len(keptFields(t, r.ToolOut, storage)) > 0):
					t.Errorf("listed as not observable (%s), but forced=%v (%s), kept fields %v: %q", why, forced, declined, keptFields(t, r.ToolOut, storage), st)
				case why == "" && !(r.Diverged && forced):
					t.Errorf("forced=%v diverged=%v, want both: %q (%s)", forced, r.Diverged, c.profile+": "+st, declined)
				}
			})
		}
	}
}

// TestFixedShapesKeepOutput runs every statement of fixedShapes without a seed.
// It does not ask what golife decided. Today it declines each of these files,
// and the output must stay the same if it ever does not.
func TestFixedShapesKeepOutput(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	h := &Harness{Golife: golifeBin, Timeout: 10 * time.Second, Reps: 1}
	for _, f := range fixedShapes {
		for i, st := range append(append([]string{}, f.pools.near...), f.pools.retain...) {
			t.Run(fmt.Sprintf("%s-%s-%d", f.profile, storageOf(st, "none"), i), func(t *testing.T) {
				t.Parallel()
				prof := FlagProfileByName(f.profile)
				src := (&FlagProgram{Profile: prof, Body: []string{strings.ReplaceAll(st, "$X", f.Expr)}}).Render()
				r := h.CheckReuse(context.Background(), t.TempDir(), src, prof.Flags)
				if r.Err != "" || r.Diverged {
					t.Errorf("err=%q diverged=%v timeout=%v stock=%q rewritten=%q\n%s", r.Err, r.Diverged, r.TimedOut, r.Stock, r.Rewritten, src)
				}
				t.Logf("transformed=%d rejected=%d", r.Transformed, r.Rejected)
			})
		}
	}
}

// TestFieldArrayIsKept shows that the typed and combined frames reach the
// rewrite that keeps a slice field's array across iterations, and that a use
// which could keep the array stops it.
func TestFieldArrayIsKept(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs programs")
	}
	h := &Harness{Golife: golifeBin, Timeout: 10 * time.Second, Reps: 1}
	for _, c := range []struct {
		profile, body string
		kept          bool
	}{
		{"typed", "for j := range val.data {\n\t\t\tval.data[j]++\n\t\t}", true},
		{"typed", "val.data = append(val.data, byte(i+3))\n\t\tkept = append(kept, val.data)", false},
		{"combined", "useN(len(val.data) + val.id)", true},
	} {
		t.Run(fmt.Sprintf("%s-%v", c.profile, c.kept), func(t *testing.T) {
			t.Parallel()
			prof := FlagProfileByName(c.profile)
			r := h.CheckReuse(context.Background(), t.TempDir(), (&FlagProgram{Profile: prof, Body: []string{c.body}}).Render(), prof.Flags)
			if r.Err != "" || r.Diverged {
				t.Fatalf("err=%q diverged=%v", r.Err, r.Diverged)
			}
			if got := keptFields(t, r.ToolOut, "val"); (len(got) == 1 && got[0] == "data") != c.kept {
				t.Errorf("kept fields %v, want data kept: %v", got, c.kept)
			}
		})
	}
}

// TestFaultSeedFlagIsValidated checks the command line of the seeds: an
// unknown one, or one without the flag of its rewrite, is an error, and a
// seeded run says on stderr and at the site that it is wrong on purpose.
func TestFaultSeedFlagIsValidated(t *testing.T) {
	if testing.Short() {
		t.Skip("runs golife")
	}
	h := &Harness{Golife: golifeBin, Timeout: 10 * time.Second, Reps: 1}
	dir := t.TempDir()
	src := (&FlagProgram{Profile: FlagProfileByName("growth"), Body: []string{"kept = append(kept, g)"}}).Render()
	if r := h.CheckReuse(context.Background(), dir, src, nil); r.Err != "" {
		t.Fatal(r.Err)
	}
	reuse := func(flags ...string) (string, string, error) {
		return run(context.Background(), filepath.Join(dir, "orig"), nil, golifeBin, append(append([]string{"reuse", "-format=json"}, flags...), ".")...)
	}
	for _, c := range [][2]string{{"force_growth", "without -growth"}, {"force_region", "without -regions"}, {"force_fields", "without -typed"}, {"FORCE_GROWTH", "must be one of"}} {
		if _, stderr, err := reuse("-fault-seed=" + c[0]); err == nil || !strings.Contains(stderr, c[1]) {
			t.Errorf("-fault-seed=%s alone: err=%v stderr=%q, want an error with %q", c[0], err, stderr, c[1])
		}
	}
	stdout, stderr, err := reuse("-growth", "-fault-seed=force_growth")
	if err != nil || !strings.Contains(stderr, "VERIFICATION ONLY: fault force_growth is seeded") {
		t.Errorf("err=%v stderr=%q", err, stderr)
	}
	if !strings.Contains(stdout, `"assumption": "SEEDED: growth decline ignored"`) {
		t.Errorf("the forced site is not marked:\n%s", stdout)
	}
	stdout, _, err = reuse("-growth", "-fault-seed=")
	if err != nil || strings.Contains(stdout, "SEEDED") {
		t.Errorf("an empty seed must be no seed: err=%v\n%s", err, stdout)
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
