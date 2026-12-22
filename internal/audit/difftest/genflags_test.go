package difftest

import (
	"context"
	"encoding/json"
	"fmt"
	"go/parser"
	"go/token"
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
	Bias        float64  `json:"bias"`
	Flags       []string `json:"flags"`
	Transformed int      `json:"transformed"`
	Rejected    int      `json:"rejected"`
	Diverged    bool     `json:"diverged"`
	Err         string   `json:"err,omitempty"`
	Stock       string   `json:"stock,omitempty"`
	Rewritten   string   `json:"rewritten,omitempty"`
	Minimised   string   `json:"minimised,omitempty"`
}

// flagBias is the retaining share for a seed: benign, mixed or mostly
// retaining, in turn.
func flagBias(seed int64) float64 { return []float64{0.0, 0.3, 0.7}[seed%3] }

// TestFlagProfilesParse checks that every profile renders Go that parses,
// for a spread of seeds and both extremes of the retaining share.
func TestFlagProfilesParse(t *testing.T) {
	for _, prof := range FlagProfiles {
		for seed := int64(1); seed <= 40; seed++ {
			for _, bias := range []float64{0, 1} {
				src := GenerateFlag(prof, seed, bias).Render()
				if _, err := parser.ParseFile(token.NewFileSet(), "main.go", src, 0); err != nil {
					t.Fatalf("%s seed %d bias %v: %v\n%s", prof.Name, seed, bias, err, src)
				}
			}
		}
	}
}

// TestFlagProfileGenerationIsDeterministic pins that a seed names one program.
func TestFlagProfileGenerationIsDeterministic(t *testing.T) {
	for _, prof := range FlagProfiles {
		a := GenerateFlag(prof, 77, 0.5).Render()
		b := GenerateFlag(prof, 77, 0.5).Render()
		if a != b {
			t.Fatalf("%s: seed 77 rendered two different programs", prof.Name)
		}
	}
}

// TestFlagProfiles runs each flag profile differentially: stock Go against
// `golife reuse` with that profile's flags. By default one seed per profile
// runs, so every pull request exercises each enabled transformation.
//
//	ALLOY_DIFFTEST_FLAG_N         seeds per profile (default 1)
//	ALLOY_DIFFTEST_SEED           first seed (default 1)
//	ALLOY_DIFFTEST_FLAG_PROFILES  comma-separated subset of profiles
//	ALLOY_DIFFTEST_FLAG_OUT       write one JSON row per run
//	ALLOY_DIFFTEST_FLAG_FIXTURES  write each minimised divergence here
//	ALLOY_DIFFTEST_STRICT         fail on any divergence or harness error
//
// A divergence is minimised by deleting body statements while the rewrite
// still differs from stock.
func TestFlagProfiles(t *testing.T) {
	n := envInt("ALLOY_DIFFTEST_FLAG_N", 1)
	seed0 := int64(envInt("ALLOY_DIFFTEST_SEED", 1))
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
	var rows []flagRow
	var wg sync.WaitGroup
	for w := 0; w < par; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			k := 0
			for j := range jobs {
				k++
				bias := flagBias(j.seed)
				prog := GenerateFlag(j.prof, j.seed, bias)
				work := filepath.Join(root, fmt.Sprintf("w%d-%d", w, k))
				r := h.CheckReuse(context.Background(), work, prog.Render(), j.prof.Flags)
				os.RemoveAll(work)
				row := flagRow{Profile: j.prof.Name, Seed: j.seed, Bias: bias, Flags: j.prof.Flags,
					Transformed: r.Transformed, Rejected: r.Rejected, Diverged: r.Diverged, Err: r.Err}
				if r.Diverged {
					row.Stock, row.Rewritten = r.Stock, r.Rewritten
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
	type tally struct{ runs, withT, sites, declined, div, errs int }
	tallies := map[string]*tally{}
	var div, errs int
	for _, r := range rows {
		tl := tallies[r.Profile]
		if tl == nil {
			tl = &tally{}
			tallies[r.Profile] = tl
		}
		tl.runs++
		tl.sites += r.Transformed
		tl.declined += r.Rejected
		if r.Transformed > 0 {
			tl.withT++
		}
		if r.Diverged {
			tl.div++
			div++
			t.Logf("DIVERGENCE %s seed=%d flags=%v stock=%q rewritten=%q\nminimised:\n%s", r.Profile, r.Seed, r.Flags, r.Stock, r.Rewritten, r.Minimised)
		}
		if r.Err != "" {
			tl.errs++
			errs++
			t.Logf("ERROR %s seed=%d: %s", r.Profile, r.Seed, r.Err)
		}
	}
	for _, prof := range profiles {
		if tl := tallies[prof.Name]; tl != nil {
			t.Logf("%-8s programs=%d transformed-programs=%d transformed-sites=%d declined-sites=%d diverged=%d errors=%d",
				prof.Name, tl.runs, tl.withT, tl.sites, tl.declined, tl.div, tl.errs)
		}
	}
	if out := os.Getenv("ALLOY_DIFFTEST_FLAG_OUT"); out != "" {
		f, err := os.Create(out)
		if err != nil {
			t.Fatal(err)
		}
		enc := json.NewEncoder(f)
		for _, r := range rows {
			enc.Encode(r)
		}
		f.Close()
	}
	if os.Getenv("ALLOY_DIFFTEST_STRICT") != "" && (div > 0 || errs > 0) {
		t.Fatalf("%d divergences, %d harness errors", div, errs)
	}
	if div > 0 {
		t.Errorf("%d divergences: a transformation changed program output", div)
	}
}
