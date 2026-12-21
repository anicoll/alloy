package analysis_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/reclaim"
)

func loadDemo(t *testing.T) *load.Program {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	prog, err := load.Load(load.Options{Dir: filepath.Join(filepath.Dir(filepath.Dir(wd)), "cmd", "demo"), Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	return prog
}

func TestContextSharesOneGraphAndSummaries(t *testing.T) {
	prog := loadDemo(t)
	ctx := analysis.Build(prog)
	if !ctx.For(prog) {
		t.Fatal("context does not belong to its program")
	}
	if ctx.Fingerprint != prog.Fingerprint {
		t.Fatalf("context fingerprint %q, want %q", ctx.Fingerprint, prog.Fingerprint)
	}
	if ctx.Graph == nil || len(ctx.Summaries) == 0 {
		t.Fatalf("context empty: graph=%v summaries=%d", ctx.Graph, len(ctx.Summaries))
	}
	// The allocation-site inventory is cached: repeated calls return
	// the same site objects, not a rebuilt inventory.
	first := ctx.AllocSites()
	second := ctx.AllocSites()
	if len(first) == 0 || len(first) != len(second) {
		t.Fatalf("AllocSites lengths %d and %d", len(first), len(second))
	}
	for i := range first {
		if first[i] != second[i] {
			t.Fatalf("AllocSites rebuilt: site %d differs between calls", i)
		}
	}
	// A context for one load does not belong to another load.
	other := loadDemo(t)
	if ctx.For(other) {
		t.Fatal("context claims a different load")
	}
}

func TestSharedContextGivesSameDecisions(t *testing.T) {
	prog := loadDemo(t)
	ctx := analysis.Build(prog)
	shared := lifetime.AnalyseWith(ctx, "test")
	plain := lifetime.Analyse(prog, "test")
	if len(shared.Sites) != len(plain.Sites) {
		t.Fatalf("shared sites %d, plain sites %d", len(shared.Sites), len(plain.Sites))
	}
	for i := range shared.Sites {
		if shared.Sites[i].ID != plain.Sites[i].ID || shared.Sites[i].Decision != plain.Sites[i].Decision || shared.Sites[i].Verification != plain.Sites[i].Verification {
			t.Errorf("site %d differs: shared %+v vs plain %+v", i, shared.Sites[i], plain.Sites[i])
		}
	}
	// Plans derived from the shared report match a fresh Build.
	sharedSet := reclaim.BuildFrom(shared, ctx, "test")
	plainSet := reclaim.Build(prog, "test")
	if len(sharedSet.Plans) != len(plainSet.Plans) {
		t.Fatalf("shared plans %d, plain plans %d", len(sharedSet.Plans), len(plainSet.Plans))
	}
	for i := range sharedSet.Plans {
		if sharedSet.Plans[i].AllocationID != plainSet.Plans[i].AllocationID || sharedSet.Plans[i].Strategy != plainSet.Plans[i].Strategy {
			t.Errorf("plan %d differs: shared %+v vs plain %+v", i, sharedSet.Plans[i], plainSet.Plans[i])
		}
	}
}
