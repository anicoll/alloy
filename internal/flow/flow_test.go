package flow_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/load"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Dir(filepath.Dir(wd)) // internal/flow -> repo root
}

func TestDemoAllocSites(t *testing.T) {
	prog, err := load.Load(load.Options{Dir: filepath.Join(repoRoot(t), "cmd", "demo"), Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	if prog.Fingerprint == "" || len(prog.Fingerprint) != 64 {
		t.Fatalf("fingerprint = %q, want 64 hex chars", prog.Fingerprint)
	}
	g := flow.Build(prog)
	sites := g.AllocSites()
	var kinds []string
	for _, s := range sites {
		kinds = append(kinds, s.Kind+"@"+s.Function.String())
		if s.InLoop {
			t.Errorf("%s unexpectedly marked in-loop", s.ID)
		}
	}
	joined := strings.Join(kinds, "; ")
	if !strings.Contains(joined, "make_slice@") || !strings.Contains(joined, "build") {
		t.Fatalf("alloc sites = %v, want a make_slice in build", kinds)
	}
	// demo forms: slice in build, chan in main, interface box alloc in main
	// (fmt.Println(<-out) boxes the byte).
	if len(sites) != 3 {
		t.Fatalf("got %d sites %v, want 3 (make_slice, make_chan, alloc box)", len(sites), kinds)
	}
}
