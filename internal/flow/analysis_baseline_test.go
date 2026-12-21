package flow_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/appendgen"
	"github.com/anicoll/alloy/internal/effects"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/reclaim"
	"github.com/anicoll/alloy/internal/region"
	"github.com/anicoll/alloy/internal/slotgen"
)

func repoRootTB(tb testing.TB) string {
	tb.Helper()
	wd, err := os.Getwd()
	if err != nil {
		tb.Fatal(err)
	}
	return filepath.Dir(filepath.Dir(wd)) // internal/flow -> repo root
}

// TestAnalysisBaselineCosts records, in the test log, the wall time of
// the structural passes and of the full consumer pipelines on cmd/demo.
// It is a measurement, not an assertion on timing: CI runs do not gate on
// it. The numbers it prints are the pre-refactor baseline for issue #118
// (B6); see docs/research/118-baseline-and-interfaces.md.
//
// "Fresh load" builds a new *load.Program for each iteration but the
// timer starts after loading, so it measures the analysis passes over
// a not-yet-analysed program, not load cost (load cost is measured
// separately below). "Warm" reuses one loaded program, which is what a
// single CLI invocation does when it builds several analyses over the
// same load. The reuse sequence forces every strategy analysis on;
// the CLI only runs region/appendgen/slotgen when their flags are
// set, so the sequence is an upper bound, not the default CLI path.
func TestAnalysisBaselineCosts(t *testing.T) {
	demo := filepath.Join(repoRoot(t), "cmd", "demo")
	loadProg := func() *load.Program {
		prog, err := load.Load(load.Options{Dir: demo, Patterns: []string{"."}})
		if err != nil {
			t.Fatal(err)
		}
		return prog
	}
	// Warm up the load path so the first timed load is not measuring
	// toolchain discovery.
	_ = loadProg()
	// Load cost itself, timed around load.Load (not the analysis).
	for i := 0; i < 3; i++ {
		start := time.Now()
		_ = loadProg()
		t.Logf("load.Load iteration %d: %s", i, time.Since(start).Round(time.Millisecond))
	}

	timeIt := func(name string, fn func(*load.Program)) {
		for i := 0; i < 3; i++ {
			prog := loadProg()
			start := time.Now()
			fn(prog)
			t.Logf("%s fresh-load iteration %d: %s", name, i, time.Since(start).Round(time.Millisecond))
		}
		prog := loadProg()
		for i := 0; i < 3; i++ {
			start := time.Now()
			fn(prog)
			t.Logf("%s warm (same load) iteration %d: %s", name, i, time.Since(start).Round(time.Millisecond))
		}
	}

	timeIt("flow.Build", func(prog *load.Program) {
		if g := flow.Build(prog); len(g.AllocSites()) == 0 {
			t.Fatal("no allocation sites")
		}
	})
	timeIt("flow.Build+effects.ComputeAll", func(prog *load.Program) {
		g := flow.Build(prog)
		if len(effects.ComputeAll(g)) == 0 {
			t.Fatal("no summaries")
		}
	})
	timeIt("lifetime.Analyse", func(prog *load.Program) {
		if rep := lifetime.Analyse(prog, "baseline"); len(rep.Sites) == 0 {
			t.Fatal("no sites")
		}
	})
	timeIt("reclaim.Build", func(prog *load.Program) {
		if set := reclaim.Build(prog, "baseline"); len(set.Plans) == 0 {
			t.Fatal("no plans")
		}
	})
	// The golife reuse plan-mode sequence before the shared context:
	// reclaim.Build (its own lifetime.Analyse + flow.Build), then a
	// second lifetime.Analyse for the verdict map, plus the strategy
	// analyses when their flags are on.
	timeIt("reuse plan-mode sequence (reclaim + lifetime + region + appendgen + slotgen)", func(prog *load.Program) {
		_ = reclaim.Build(prog, "baseline")
		_ = lifetime.Analyse(prog, "baseline")
		_ = region.Analyse(prog, "baseline")
		_ = appendgen.Analyse(prog, "baseline")
		_ = slotgen.Analyse(prog, "baseline")
	})
	// The same work through one shared context (#118 B6): one graph,
	// one summaries pass, one lifetime report (one model check), and
	// plans derived from it. Recorded in the context PR's notes.
	timeIt("shared-context reuse sequence (one context, one lifetime report)", func(prog *load.Program) {
		ctx := analysis.Build(prog)
		rep := lifetime.AnalyseWith(ctx, "baseline")
		_ = reclaim.BuildFrom(rep, ctx, "baseline")
		_ = region.AnalyseWith(ctx, "baseline")
		_ = appendgen.AnalyseWith(ctx, "baseline")
		_ = slotgen.AnalyseWith(ctx, "baseline")
	})
}

func BenchmarkFlowBuildDemo(b *testing.B) {
	demo := filepath.Join(repoRootTB(b), "cmd", "demo")
	prog, err := load.Load(load.Options{Dir: demo, Patterns: []string{"."}})
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		flow.Build(prog)
	}
}

func BenchmarkBuildAndComputeAllDemo(b *testing.B) {
	demo := filepath.Join(repoRootTB(b), "cmd", "demo")
	prog, err := load.Load(load.Options{Dir: demo, Patterns: []string{"."}})
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		effects.ComputeAll(flow.Build(prog))
	}
}

func BenchmarkLifetimeAnalyseDemo(b *testing.B) {
	demo := filepath.Join(repoRootTB(b), "cmd", "demo")
	prog, err := load.Load(load.Options{Dir: demo, Patterns: []string{"."}})
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		lifetime.Analyse(prog, "bench")
	}
}
