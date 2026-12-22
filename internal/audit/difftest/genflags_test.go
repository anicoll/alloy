package difftest

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	gotypes "go/types"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// flagRow is one differential run of a flag-profile program.
type flagRow struct {
	Profile     string   `json:"profile"`
	Seed        int64    `json:"seed"`
	Mix         Mix      `json:"mix"`
	Flags       []string `json:"flags"`
	Transformed int      `json:"transformed"`
	Rejected    int      `json:"rejected"`
	// Strategies counts transformed sites by the rewrite that decided them.
	Strategies map[string]int `json:"strategies,omitempty"`
	// Retaining counts statements that keep a reference. RetainedRewritten
	// says the storage behind one of them was rewritten all the same, and
	// FeatureRewritten that the storage a family's named feature acts on in
	// the loop was.
	Retaining         int  `json:"retaining_statements"`
	RetainedRewritten bool `json:"retained_rewritten,omitempty"`
	FeatureRewritten  bool `json:"feature_rewritten,omitempty"`
	// Outcome is the program's class: transformed, declined (sites seen,
	// none rewritten), no_site, discrepancy or error. Only transformed
	// programs are evidence about a rewrite.
	Outcome  string `json:"outcome"`
	Compiled bool   `json:"compiled"`
	Hash     string `json:"program_sha256"`
	Diverged bool   `json:"diverged"`
	// Timeout marks a divergence that is the time limit, not other output.
	Timeout   bool   `json:"timeout,omitempty"`
	Err       string `json:"err,omitempty"`
	Stock     string `json:"stock,omitempty"`
	Rewritten string `json:"rewritten,omitempty"`
	Minimised string `json:"minimised,omitempty"`
}

// TestFlagProfilesParse checks that every profile renders Go that parses,
// for a spread of seeds and both extremes of the retaining share.
func TestFlagProfilesParse(t *testing.T) {
	for _, prof := range FlagProfiles {
		for seed := int64(1); seed <= 40; seed++ {
			for _, mix := range []Mix{FlagMix(seed), {1, 0}, {0, 1}} {
				src := generateFlag(prof, seed, mix).Render()
				if _, err := parser.ParseFile(token.NewFileSet(), "main.go", src, 0); err != nil {
					t.Fatalf("%s seed %d mix %v: %v\n%s", prof.Name, seed, mix, err, src)
				}
			}
		}
	}
}

// drawnTargets returns every pool a seed of the family draws from.
func drawnTargets(prof *FlagProfile) []target {
	if prof.Must == nil {
		return prof.Targets
	}
	return append([]target{{prof.Targets[0].Expr, prof.Must}}, prof.Targets...)
}

// fixedTargets returns the family's pools that no seed draws from.
func fixedTargets(prof *FlagProfile) []target {
	var out []target
	for _, f := range fixedShapes {
		if f.profile == prof.Name {
			out = append(out, f.target)
		}
	}
	return out
}

// TestNoSeedDrawsAFixedShape: one such statement would keep golife from
// rewriting anything in the program.
func TestNoSeedDrawsAFixedShape(t *testing.T) {
	fixed := map[string]bool{}
	for _, f := range fixedShapes {
		for _, st := range append(append([]string{}, f.pools.near...), f.pools.retain...) {
			fixed[st] = true
		}
	}
	for _, prof := range FlagProfiles {
		for _, tg := range drawnTargets(prof) {
			for _, st := range tg.pools.with(stmtPools{benign: append(append([]string{}, tg.pools.near...), tg.pools.retain...)}).benign {
				text := st
				for _, part := range partsOf(st) {
					text += preludeParts[part].decls
				}
				if fixed[st] || strings.Contains(text, "//line ") {
					t.Errorf("%s draws a statement that belongs in fixedShapes: %s", prof.Name, st)
				}
			}
		}
	}
}

// TestFlagStatementsCompile type-checks each statement on its own, twice in
// one body, which finds a missing on-demand part or a redeclaration, and then
// every statement of the family together.
func TestFlagStatementsCompile(t *testing.T) {
	fset := token.NewFileSet()
	conf := gotypes.Config{Importer: importer.ForCompiler(fset, "source", nil)}
	check := func(prof *FlagProfile, body []string) {
		t.Helper()
		src := (&FlagProgram{Profile: prof, Body: body}).Render()
		f, err := parser.ParseFile(fset, "main.go", src, 0)
		if err == nil {
			_, err = conf.Check("main", fset, []*ast.File{f}, nil)
		}
		if err != nil {
			t.Errorf("%s: %v\n%s", prof.Name, err, src)
		}
	}
	for _, prof := range FlagProfiles {
		var all []string
		for _, tg := range append(drawnTargets(prof), fixedTargets(prof)...) {
			for _, pool := range [][]string{tg.pools.benign, tg.pools.near, tg.pools.retain} {
				for _, st := range pool {
					st = strings.ReplaceAll(st, "$X", tg.Expr)
					check(prof, []string{st, st})
					all = append(all, st)
				}
			}
		}
		check(prof, append(all, all...))
	}
}

// TestFlagProfileGenerationIsDeterministic pins that a seed names one program.
func TestFlagProfileGenerationIsDeterministic(t *testing.T) {
	for _, prof := range FlagProfiles {
		a := GenerateFlag(prof, 77).Render()
		b := GenerateFlag(prof, 77).Render()
		if a != b {
			t.Fatalf("%s: seed 77 rendered two different programs", prof.Name)
		}
	}
}

// ownRewrites is what a family's programs must show was rewritten: strategies
// (ReuseSite.Strategy), or featureStorage. A family rewritten only by another
// strategy says nothing about its own.
type ownRewrites struct {
	always []string // in any run with an all-benign seed
	large  []string // in a run of largeRun seeds or more
}

const (
	largeRun = 100
	// featureStorage stands for the buffer a family's named feature acts on
	// in the loop. The method-value and reflection families do not list it:
	// the re-entry guard declines every such loop, so they rewrite only beside
	// the feature, and the count in the log says so.
	featureStorage = "feature storage"
)

// familyRewrites covers every family. summarise_flags.py holds the same table
// for a campaign's rows and refuses a family it does not know.
var familyRewrites = map[string]ownRewrites{
	"bytes":        {always: []string{"buffer"}},
	"typed":        {always: []string{"typed_record"}},
	"typedslices":  {always: []string{"typed_slice"}},
	"growth":       {always: []string{"growth"}},
	"slots":        {always: []string{"slot"}},
	"regions":      {always: []string{"region"}},
	"generics":     {always: []string{"buffer", "typed_record"}, large: []string{featureStorage}},
	"methodvalues": {always: []string{"buffer"}},
	"reflection":   {always: []string{"buffer"}},
	"combined":     {always: []string{anyStrategy}, large: []string{"buffer", "growth", "region", "typed_record", "typed_slice"}},
	// The slot strategy beside each enabled one.
	"combinedslots": {always: []string{"slot"}, large: []string{"buffer", "growth", "region", "slot", "typed_record", "typed_slice"}},
}

// anyStrategy is met by a rewrite of any kind.
const anyStrategy = "any strategy"

// TestFlagProfiles runs each flag profile differentially: stock Go against
// `golife reuse` with that profile's flags. By default two seeds per profile
// run, so every pull request exercises each enabled transformation.
//
//	ALLOY_DIFFTEST_FLAG_N         seeds per profile (default 2)
//	ALLOY_DIFFTEST_SEED           first seed (default 4)
//	ALLOY_DIFFTEST_FLAG_PROFILES  comma-separated subset of profiles
//	ALLOY_DIFFTEST_FLAG_OUT       write one JSON row per run
//	ALLOY_DIFFTEST_FLAG_FIXTURES  write each minimised divergence here
//	ALLOY_DIFFTEST_FLAG_CHUNK     the run is one chunk of a larger range, whose
//	                              caller applies the positive control
//
// The positive control: every family needs a program rewritten by its own
// strategy, and in a run of 100 seeds or more combined needs one for each of
// its strategies (familyRewrites). It is a property of a seed range, not of a chunk: a few
// seeds in a row may all retain, and a sound transformer then declines them
// all. campaign.sh therefore sets ALLOY_DIFFTEST_FLAG_CHUNK, which only logs
// what the chunk lacks, and summarise_flags.py applies the control to the
// whole range. With the variable set, a failing exit status always has a row
// that explains it.
//
// A divergence is minimised by deleting body statements while the rewrite
// still differs from stock.
func TestFlagProfiles(t *testing.T) {
	n := envInt("ALLOY_DIFFTEST_FLAG_N", 2)
	seed0 := int64(envInt("ALLOY_DIFFTEST_SEED", 4)) // 4 is all benign, 5 mostly retaining
	if n < 1 {
		t.Fatalf("ALLOY_DIFFTEST_FLAG_N=%d runs nothing", n)
	}
	profiles := FlagProfiles
	if s := os.Getenv("ALLOY_DIFFTEST_FLAG_PROFILES"); s != "" {
		profiles = nil
		for _, name := range strings.Split(s, ",") {
			p := FlagProfileByName(strings.TrimSpace(name))
			if p == nil {
				t.Fatalf("unknown flag profile %q", name)
			}
			profiles = append(profiles, p)
		}
	}
	h := &Harness{Golife: golifeBin, Timeout: 10 * time.Second, Reps: envInt("ALLOY_DIFFTEST_REPS", 2)}
	par := envInt("ALLOY_DIFFTEST_PAR", 3)
	root := t.TempDir()
	type job struct {
		prof *FlagProfile
		seed int64
	}
	jobs := make(chan job)
	var mu sync.Mutex
	// Rows are written as they finish, so an interrupted run keeps them.
	var enc *json.Encoder
	if out := os.Getenv("ALLOY_DIFFTEST_FLAG_OUT"); out != "" {
		f, err := os.Create(out)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		enc = json.NewEncoder(f)
	}
	var rows []flagRow
	var wg sync.WaitGroup
	for w := 0; w < par; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			k := 0
			for j := range jobs {
				k++
				prog := GenerateFlag(j.prof, j.seed)
				work := filepath.Join(root, fmt.Sprintf("w%d-%d", w, k))
				r := h.CheckReuse(context.Background(), work, prog.Render(), j.prof.Flags)
				os.RemoveAll(work)
				row := flagRow{Profile: j.prof.Name, Seed: j.seed, Mix: FlagMix(j.seed), Flags: j.prof.Flags,
					Transformed: r.Transformed, Rejected: r.Rejected, Diverged: r.Diverged, Timeout: r.TimedOut, Err: r.Err,
					Retaining: len(prog.Retained), Compiled: r.Compiled, Hash: fmt.Sprintf("%x", sha256.Sum256([]byte(prog.Render())))}
				for _, s := range r.Sites {
					if s.Transformed {
						if row.Strategies == nil {
							row.Strategies = map[string]int{}
						}
						row.Strategies[s.Strategy()]++
						for _, x := range prog.Retained {
							row.RetainedRewritten = row.RetainedRewritten || s.Holds(x)
						}
						row.FeatureRewritten = row.FeatureRewritten || prog.Feature != "" && s.Holds(prog.Feature)
					}
				}
				switch {
				case r.Err != "":
					row.Outcome = "error"
				case r.Diverged:
					row.Outcome = "discrepancy"
				case r.Transformed > 0:
					row.Outcome = "transformed"
				case r.Rejected > 0:
					row.Outcome = "declined"
				default:
					row.Outcome = "no_site"
				}
				if r.Diverged {
					row.Stock, row.Rewritten = r.Stock, r.Rewritten
					// Logged at once: a run that later times out still says
					// what it found.
					t.Logf("DIVERGENCE %s seed=%d timeout=%v flags=%v stock=%q rewritten=%q", j.prof.Name, j.seed, r.TimedOut, j.prof.Flags, r.Stock, r.Rewritten)
					m := 0
					min := MinimiseFlag(prog, func(src string) bool {
						m++
						mw := filepath.Join(root, fmt.Sprintf("w%d-%d-min%d", w, k, m))
						defer os.RemoveAll(mw)
						// The same kind only: a timeout on a loaded machine must
						// not stand for a difference in output.
						c := h.CheckReuse(context.Background(), mw, src, j.prof.Flags)
						return c.Diverged && c.TimedOut == r.TimedOut
					})
					row.Minimised = min.Render()
					if dir := os.Getenv("ALLOY_DIFFTEST_FLAG_FIXTURES"); dir != "" {
						id := fmt.Sprintf("flag-%s-%d", j.prof.Name, j.seed)
						err := WriteFixture(dir, Fixture{
							ID: id, Seed: j.seed, Profile: j.prof.Name,
							Original: prog.Render(), Minimised: row.Minimised,
							Expected: r.Stock, Actual: r.Rewritten,
							Command:     fmt.Sprintf("ALLOY_DIFFTEST_FLAG_PROFILES=%s ALLOY_DIFFTEST_SEED=%d ALLOY_DIFFTEST_FLAG_N=1 go test -count=1 ./internal/audit/difftest -run 'TestFlagProfiles$' -v", j.prof.Name, j.seed),
							Description: fmt.Sprintf("golife reuse %s changed the output of a generated %s program.", strings.Join(j.prof.Flags, " "), j.prof.Name),
						})
						if err != nil {
							t.Errorf("%s seed=%d: the divergence's fixture was not written: %v", j.prof.Name, j.seed, err)
						}
					}
				}
				mu.Lock()
				rows = append(rows, row)
				if enc != nil {
					if err := enc.Encode(row); err != nil {
						t.Error(err)
					}
				}
				mu.Unlock()
			}
		}(w)
	}
	for _, prof := range profiles {
		for i := 0; i < n; i++ {
			jobs <- job{prof, seed0 + int64(i)}
		}
	}
	close(jobs)
	wg.Wait()
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Profile != rows[j].Profile {
			return rows[i].Profile < rows[j].Profile
		}
		return rows[i].Seed < rows[j].Seed
	})
	type tally struct {
		runs, compiled, withT, retT, featT, declined, noSite, div, errs int
		distinct                                                        map[string]bool
		// Rewritten sites and programs by strategy.
		sites, programs map[string]int
	}
	tallies := map[string]*tally{}
	var div, timeouts, errs int
	for _, r := range rows {
		tl := tallies[r.Profile]
		if tl == nil {
			tl = &tally{distinct: map[string]bool{}, sites: map[string]int{}, programs: map[string]int{}}
			tallies[r.Profile] = tl
		}
		tl.runs++
		tl.distinct[r.Hash] = true
		if r.Compiled {
			tl.compiled++
		}
		if r.Transformed > 0 && r.Err == "" {
			tl.withT++
			for k, n := range r.Strategies {
				tl.sites[k] += n
				tl.programs[k]++
			}
			if r.RetainedRewritten {
				tl.retT++
			}
			if r.FeatureRewritten {
				tl.featT++
			}
		}
		switch r.Outcome {
		case "declined":
			tl.declined++
		case "no_site":
			tl.noSite++
		}
		if r.Diverged {
			tl.div++
			div++
			if r.Timeout {
				timeouts++
			}
			t.Logf("minimised %s seed=%d:\n%s", r.Profile, r.Seed, r.Minimised)
		}
		if r.Err != "" {
			tl.errs++
			errs++
			t.Logf("ERROR %s seed=%d: %s", r.Profile, r.Seed, r.Err)
		}
	}
	report := func(prof *FlagProfile) {
		if tl := tallies[prof.Name]; tl != nil {
			t.Logf("%-13s programs=%d distinct=%d compiled=%d transformed=%d (retained storage %d, feature storage %d) declined=%d no-site=%d diverged=%d errors=%d programs-by-strategy=%v sites-by-strategy=%v",
				prof.Name, tl.runs, len(tl.distinct), tl.compiled, tl.withT, tl.retT, tl.featT, tl.declined, tl.noSite, tl.div, tl.errs, tl.programs, tl.sites)
		}
	}
	t.Log("== enabled strategies ==")
	for _, prof := range profiles {
		if !prof.OffByDefault() {
			report(prof)
		}
	}
	t.Log("== -slots: switched off by default, verification only ==")
	for _, prof := range profiles {
		if prof.OffByDefault() {
			report(prof)
		}
	}
	if errs > 0 {
		t.Errorf("%d harness errors: those programs were not compared", errs)
	}
	// Positive control, see the comment above. Every fourth seed is all
	// benign, so four in a row must show each family's own rewrite.
	chunk := os.Getenv("ALLOY_DIFFTEST_FLAG_CHUNK") != ""
	for _, prof := range profiles {
		tl, own := tallies[prof.Name], familyRewrites[prof.Name]
		if len(own.always) == 0 {
			t.Errorf("%s: familyRewrites does not say what the family must rewrite", prof.Name)
		}
		for _, c := range []struct {
			names    []string
			required bool
		}{{own.always, n >= 4 || seed0%4 == 0}, {own.large, n >= largeRun}} {
			for _, name := range c.names {
				have := tl.programs[name]
				switch name {
				case anyStrategy:
					have = tl.withT
				case featureStorage:
					have = tl.featT
				}
				switch {
				case have > 0:
				case c.required && !chunk:
					t.Errorf("%s: no generated program was rewritten by %s, so that rewrite was not compared", prof.Name, name)
				default:
					t.Logf("%s: no program of this run was rewritten by %s, which only a larger run must show", prof.Name, name)
				}
			}
		}
	}
	if div > 0 {
		t.Errorf("%d divergences: in %d a transformation changed program output, in %d the rewritten program hit the time limit", div, div-timeouts, timeouts)
	}
}
