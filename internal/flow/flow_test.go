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
	// The demo intentionally exercises several patterns; assert the
	// observable inventory (kinds in named functions), not an exact
	// count that changes whenever a pattern is added.
	for _, want := range []string{
		"make_slice@", // build / pair / instantiated buildG[byte]
		"make_chan@",  // recv1's channel
		"alloc@",      // constant-size slices, captured slots, interface boxes
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("alloc sites = %v, want a site containing %q", kinds, want)
		}
	}
	for _, wantFn := range []string{"build", "pair", "buildG[byte]", "localSum", "launchEscaped"} {
		if !strings.Contains(joined, wantFn) {
			t.Fatalf("alloc sites = %v, want a site in %s", kinds, wantFn)
		}
	}
	// Generic origins must not double-report their instantiations:
	// no site may be attributed to the origin buildG itself.
	for _, s := range sites {
		if strings.HasSuffix(s.Function.String(), ".buildG") {
			t.Fatalf("generic origin site reported (instantiation expected): %s", s.ID)
		}
	}
}
