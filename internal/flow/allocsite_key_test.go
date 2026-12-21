package flow_test

import (
	"path/filepath"
	"testing"

	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/load"
)

func TestAllocSiteKeyIsCanonical(t *testing.T) {
	prog, err := load.Load(load.Options{Dir: filepath.Join(repoRoot(t), "cmd", "demo"), Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	sites := flow.Build(prog).AllocSites()
	if len(sites) == 0 {
		t.Fatal("no allocation sites")
	}
	seen := map[string]bool{}
	for _, s := range sites {
		if !s.Key.Disambiguated() {
			t.Errorf("site %s: Key %v is not disambiguated", s.ID, s.Key)
		}
		if s.Key.Package != "github.com/anicoll/alloy/cmd/demo" {
			t.Errorf("site %s: Key.Package = %q", s.ID, s.Key.Package)
		}
		if s.Key.Kind != s.Kind {
			t.Errorf("site %s: Key.Kind = %q, want %q", s.ID, s.Key.Kind, s.Kind)
		}
		if s.Key.Position() != s.Position {
			t.Errorf("site %s: Key.Position() = %q, want %q", s.ID, s.Key.Position(), s.Position)
		}
		if s.Key.String() != s.ID {
			t.Errorf("site %s: Key.String() = %q, want legacy ID unchanged", s.ID, s.Key.String())
		}
		if seen[s.Key.String()] {
			t.Errorf("duplicate allocation key %q", s.Key.String())
		}
		seen[s.Key.String()] = true
	}
}
