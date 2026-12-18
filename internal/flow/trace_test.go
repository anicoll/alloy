package flow_test

import (
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/load"
)

func TestDeepTraceDemoTarget(t *testing.T) {
	prog, err := load.Load(load.Options{Dir: filepath.Join(repoRoot(t), "cmd", "demo"), Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	g := flow.Build(prog)
	var site *flow.AllocSite
	for _, s := range g.AllocSites() {
		if s.Kind == "make_slice" {
			site = s
		}
	}
	if site == nil {
		t.Fatal("make_slice site not found")
	}
	starts := map[ssa.Value][]string{site.Value: {"alloc slice backing store"}}
	tr := g.TraceFrom(site, starts, flow.DeepMode)
	if len(tr.Blockers) != 0 {
		t.Fatalf("target trace blockers = %+v, want none", tr.Blockers)
	}
	if len(tr.Returns) != 1 {
		t.Fatalf("returns = %d, want 1 (build result)", len(tr.Returns))
	}
	if len(tr.Spawns) != 1 || !strings.Contains(tr.Spawns[0].Callee.String(), "consume") {
		t.Fatalf("spawns = %+v, want one spawn to consume", tr.Spawns)
	}
	foundLoad := false
	for _, a := range tr.Accesses {
		if a.Kind == "load_scalar" && strings.Contains(a.Func.String(), "consume") {
			foundLoad = true
		}
	}
	if !foundLoad {
		t.Fatalf("accesses = %+v, want scalar load in consume", tr.Accesses)
	}
}
