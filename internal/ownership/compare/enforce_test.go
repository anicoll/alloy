package compare

import (
	"bufio"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/appendgen"
	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/ownership"
	"github.com/anicoll/alloy/internal/ownership/decisions"
	"github.com/anicoll/alloy/internal/reclaim"
	"github.com/anicoll/alloy/internal/region"
	"github.com/anicoll/alloy/internal/reuse"
	"github.com/anicoll/alloy/internal/slotgen"
)

// baseline lists what 8c13d337a rewrote: "# fixture" for every program that was
// measured, then one line per strategy and allocation. Regenerate it only from
// that commit's strategies.
const baseline = "../../../docs/research/171/baseline-rewrites.txt"

// benches are the development workloads. The others under bench/ belong to the
// holdout or to nobody here, and are not read.
var benches = []string{"bench/slotcache", "bench/reusebuf", "bench/appendgrow", "bench/typedreuse", "bench/regioncohort"}

// records asks for every strategy's decisions on one program, without trust
// and without the compiler stack filter, so that as many sites as possible are
// compared.
func records(dir string) ([]ownership.Record, error) {
	pattern := "./..."
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); err != nil {
		pattern = "."
	}
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{pattern}})
	if err != nil {
		return nil, err
	}
	ctx := analysis.Build(prog)
	plans := reclaim.BuildFrom(lifetime.AnalyseWith(ctx, "compare"), ctx, "compare")
	return decisions.Build(decisions.Input{Ctx: ctx, Revision: "test", Options: reuse.Options{
		Plans: plans, Typed: plans, Growth: true, Appends: appendgen.AnalyseWith(ctx, "compare"),
		Slots: slotgen.AnalyseForRewrite(ctx, "compare"), Regions: region.AnalyseWith(ctx, "compare"),
	}})
}

// TestEnforcement compares what the backend rewrites with what the shared
// decision says, and both with the baseline commit:
//
//	ALLOY_OWNERSHIP_ALL=1 go test ./internal/ownership/compare -run TestEnforcement -v
//
// It fails when an allocation is rewritten that the baseline did not rewrite.
// Losing one is reported, not failed: every loss is explained in
// docs/research/171. ALLOY_OWNERSHIP_BASELINE names a file to write what is
// rewritten now, in the baseline's form.
func TestEnforcement(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	dirs := fixtures(t)
	for _, b := range benches {
		dirs = append(dirs, filepath.Join(root, b))
	}
	var (
		mu   sync.Mutex
		wg   sync.WaitGroup
		sem  = make(chan struct{}, 2)
		recs = map[string][]ownership.Record{}
	)
	for _, dir := range dirs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			name, _ := filepath.Rel(root, dir)
			rs, err := records(dir)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				t.Errorf("NOT COMPARED %s: %v", name, err)
				return
			}
			recs[name] = rs
		}()
	}
	wg.Wait()

	measured, before := readBaseline(t)
	type count struct{ kept, declined, authorised, factsOnly, lost, gained, records int }
	counts := map[string]*count{}
	var now strings.Builder
	for _, name := range slices.Sorted(maps.Keys(recs)) {
		fmt.Fprintf(&now, "# %s\n", name)
		after := map[string]bool{}
		for _, r := range recs[name] {
			c := counts[r.Strategy]
			if c == nil {
				c = &count{}
				counts[r.Strategy] = c
			}
			c.records++
			line := fmt.Sprintf("%s %s %s %s", name, r.Strategy, r.AllocationID.String(), r.SourcePosition)
			facts := slices.ContainsFunc(r.Blockers, func(b ownership.Blocker) bool {
				return b.Source == ownership.SourceTrace || b.Source == ownership.SourceEffects || b.Source == ownership.SourceHolder || b.Source == ownership.SourceID
			})
			switch rewritten := r.EmittedDiff != ""; {
			case rewritten && r.Decision == "authorise":
				c.kept++
			case rewritten:
				c.declined++
				var open []string
				for _, o := range r.Obligations {
					if o.Status == ownership.Open {
						open = append(open, o.Name)
					}
				}
				var why []string
				for _, b := range r.Blockers {
					why = append(why, b.Name+"@"+b.Position)
				}
				t.Logf("REWRITTEN, DECLINED IF ENFORCED %s: open %s: %s", line, strings.Join(open, ","), strings.Join(why, " "))
			case r.Decision == "authorise":
				c.authorised++
			case !facts:
				c.factsOnly++
			}
			if r.EmittedDiff == "" {
				continue
			}
			after[line] = true
			fmt.Fprintln(&now, line)
			if measured[name] && !before[line] {
				c.gained++
				t.Errorf("NEWLY REWRITTEN %s", line)
			}
		}
		for line := range before {
			if f := strings.Fields(line); f[0] == name && !after[line] {
				counts[f[1]].lost++
				t.Logf("NO LONGER REWRITTEN %s", line)
			}
		}
	}
	for _, s := range slices.Sorted(maps.Keys(counts)) {
		c := counts[s]
		t.Logf("%-8s %5d records: %d rewritten and authorised, %d rewritten but declined by the decision; against the baseline %d gained, %d lost; not rewritten: %d authorised (backend shape), %d with no shared fact (the strategy's own obligation is open)",
			s, c.records, c.kept, c.declined, c.gained, c.lost, c.authorised, c.factsOnly)
	}
	if p := os.Getenv("ALLOY_OWNERSHIP_BASELINE"); p != "" {
		if err := os.WriteFile(p, []byte(now.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func readBaseline(t *testing.T) (measured, lines map[string]bool) {
	t.Helper()
	measured, lines = map[string]bool{}, map[string]bool{}
	f, err := os.Open(baseline)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for sc := bufio.NewScanner(f); sc.Scan(); {
		if name, ok := strings.CutPrefix(sc.Text(), "# "); ok {
			measured[name] = true
		} else {
			lines[sc.Text()] = true
		}
	}
	return measured, lines
}
