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
	Outcome   string `json:"outcome"`
	Compiled  bool   `json:"compiled"`
	Hash      string `json:"program_sha256"`
	Diverged  bool   `json:"diverged"`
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
		targets := prof.Targets
		if prof.Must != nil {
			targets = append([]target{{targets[0].Expr, prof.Must}}, targets...)
		}
		var all []string
		for _, tg := range targets {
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

// TestFlagProfiles runs each flag profile differentially: stock Go against
// `golife reuse` with that profile's flags. By default two seeds per profile
// run, so every pull request exercises each enabled transformation.
//
//	ALLOY_DIFFTEST_FLAG_N         seeds per profile (default 2)
//	ALLOY_DIFFTEST_SEED           first seed (default 4)
//	ALLOY_DIFFTEST_FLAG_PROFILES  comma-separated subset of profiles
//	ALLOY_DIFFTEST_FLAG_OUT       write one JSON row per run
//	ALLOY_DIFFTEST_FLAG_FIXTURES  write each minimised divergence here
//
// A divergence is minimised by deleting body statements while the rewrite
// still differs from stock.
func TestFlagProfiles(t *testing.T) {
	n := envInt("ALLOY_DIFFTEST_FLAG_N", 2)
	seed0 := int64(envInt("ALLOY_DIFFTEST_SEED", 4)) // 4 is all benign, 5 mostly retaining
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
					Transformed: r.Transformed, Rejected: r.Rejected, Diverged: r.Diverged, Err: r.Err,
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
					t.Logf("DIVERGENCE %s seed=%d flags=%v stock=%q rewritten=%q", j.prof.Name, j.seed, j.prof.Flags, r.Stock, r.Rewritten)
					m := 0
					min := MinimiseFlag(prog, func(src string) bool {
						m++
						mw := filepath.Join(root, fmt.Sprintf("w%d-%d-min%d", w, k, m))
						defer os.RemoveAll(mw)
						return h.CheckReuse(context.Background(), mw, src, j.prof.Flags).Diverged
					})
					row.Minimised = min.Render()
					if dir := os.Getenv("ALLOY_DIFFTEST_FLAG_FIXTURES"); dir != "" {
						id := fmt.Sprintf("flag-%s-%d", j.prof.Name, j.seed)
						WriteFixture(dir, Fixture{
							ID: id, Seed: j.seed, Profile: j.prof.Name,
							Original: prog.Render(), Minimised: row.Minimised,
							Expected: r.Stock, Actual: r.Rewritten,
							Command:     fmt.Sprintf("ALLOY_DIFFTEST_FLAG_PROFILES=%s ALLOY_DIFFTEST_SEED=%d go test ./internal/audit/difftest -run 'TestFlagProfiles$' -v", j.prof.Name, j.seed),
							Description: fmt.Sprintf("golife reuse %s changed the output of a generated %s program.", strings.Join(j.prof.Flags, " "), j.prof.Name),
						})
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
		strategies                                                      map[string]int
	}
	tallies := map[string]*tally{}
	var div, errs int
	for _, r := range rows {
		tl := tallies[r.Profile]
		if tl == nil {
			tl = &tally{distinct: map[string]bool{}, strategies: map[string]int{}}
			tallies[r.Profile] = tl
		}
		tl.runs++
		tl.distinct[r.Hash] = true
		if r.Compiled {
			tl.compiled++
		}
		for k, n := range r.Strategies {
			tl.strategies[k] += n
		}
		if r.Transformed > 0 && r.Err == "" {
			tl.withT++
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
			t.Logf("minimised %s seed=%d:\n%s", r.Profile, r.Seed, r.Minimised)
		}
		if r.Err != "" {
			tl.errs++
			errs++
			t.Logf("ERROR %s seed=%d: %s", r.Profile, r.Seed, r.Err)
		}
	}
	for _, prof := range profiles {
		if tl := tallies[prof.Name]; tl != nil {
			t.Logf("%-12s programs=%d distinct=%d compiled=%d transformed=%d (retained storage %d, feature storage %d) declined=%d no-site=%d diverged=%d errors=%d sites=%v",
				prof.Name, tl.runs, len(tl.distinct), tl.compiled, tl.withT, tl.retT, tl.featT, tl.declined, tl.noSite, tl.div, tl.errs, tl.strategies)
		}
	}
	if errs > 0 {
		t.Errorf("%d harness errors: those programs were not compared", errs)
	}
	// Positive control: a run in which a family rewrote nothing compared
	// nothing. Every fourth seed is all benign.
	for _, prof := range profiles {
		if tl := tallies[prof.Name]; tl.withT == 0 && (n >= 4 || seed0%4 == 0) {
			t.Errorf("%s: no generated program was rewritten, so nothing was compared", prof.Name)
		}
	}
	if div > 0 {
		t.Errorf("%d divergences: a transformation changed program output", div)
	}
}
