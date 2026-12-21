package flow_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/anicoll/alloy/internal/allocid"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/load"
)

// TestAllocSiteKeysDistinctEndToEnd loads a real program with two
// allocations on one source line and one generic function instantiated
// twice at one source position, and checks the flow-produced keys are
// distinct and joinable exactly only with a disambiguator (issue #118
// B7). The fabricated-ID cases live in internal/allocid; this test
// proves the SSA layer actually produces the distinctions.
func TestAllocSiteKeysDistinctEndToEnd(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/distinct\n\ngo 1.23\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	src := `package distinct

func pair(n int) ([]byte, []byte) {
	a, b := make([]byte, n), make([]byte, n + 1)
	a[0] = 1
	b[0] = 2
	return a, b
}

func makeG[T any](n int, v T) []T {
	b := make([]T, n)
	b[0] = v
	return b
}

func use() {
	_, _ = pair(1)
	_ = makeG[int](1, 1)
	_ = makeG[string](1, "x")
}
`
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	sites := flow.Build(prog).AllocSites()
	byKey := map[string]*flow.AllocSite{}
	for _, s := range sites {
		if s.Key.Synthetic() {
			t.Fatalf("site %s has synthetic Key %v", s.ID, s.Key)
		}
		if s.Key.Position() != s.Position {
			t.Errorf("site %s: Key.Position() = %q, want legacy Position %q", s.ID, s.Key.Position(), s.Position)
		}
		if s.Key.String() != s.ID {
			t.Errorf("site %s: Key.String() = %q", s.ID, s.Key.String())
		}
		if prev, dup := byKey[s.Key.String()]; dup {
			t.Fatalf("duplicate Key %q for %s and %s", s.Key.String(), prev.ID, s.ID)
		}
		byKey[s.Key.String()] = s
	}

	// Two allocations on one line: same file/line, different column
	// and ordinal, both in pair.
	var pairSites []*flow.AllocSite
	for _, s := range sites {
		if s.Key.Function == "example.com/distinct.pair" {
			pairSites = append(pairSites, s)
		}
	}
	if len(pairSites) != 2 {
		t.Fatalf("pair sites = %d, want 2 (%v)", len(pairSites), sites)
	}
	if pairSites[0].Key.Line != pairSites[1].Key.Line || pairSites[0].Key.Column == pairSites[1].Key.Column {
		t.Errorf("pair keys = %v, %v: want same line, different columns", pairSites[0].Key, pairSites[1].Key)
	}
	if pairSites[0].Key.Ordinal == pairSites[1].Key.Ordinal {
		t.Errorf("pair keys share ordinal %d", pairSites[0].Key.Ordinal)
	}
	// A line-only want is ambiguous; a column-aware want is exact.
	lineOnly := allocid.ID{Package: "example.com/distinct", File: pairSites[0].Key.File, Line: pairSites[0].Key.Line}
	if _, kind := allocid.Lookup(lineOnly, pairSites, func(s *flow.AllocSite) allocid.ID { return s.Key }); kind != allocid.JoinAmbiguous {
		t.Fatalf("line-only Lookup over pair sites = %s, want ambiguous", kind)
	}
	if _, kind := allocid.Lookup(pairSites[0].Key, pairSites, func(s *flow.AllocSite) allocid.ID { return s.Key }); kind != allocid.JoinExact {
		t.Fatalf("disambiguated Lookup over pair sites = %s, want exact", kind)
	}

	// Generic instantiations share one source position but have
	// distinct function identities, so their keys differ.
	var genericSites []*flow.AllocSite
	for _, s := range sites {
		if s.Key.Function == "example.com/distinct.makeG[int]" || s.Key.Function == "example.com/distinct.makeG[string]" {
			genericSites = append(genericSites, s)
		}
	}
	if len(genericSites) != 2 {
		t.Fatalf("generic sites = %d, want 2 (%v)", len(genericSites), sites)
	}
	if genericSites[0].Key.Line != genericSites[1].Key.Line || genericSites[0].Key.Column != genericSites[1].Key.Column {
		t.Errorf("generic keys = %v, %v: want shared source position", genericSites[0].Key, genericSites[1].Key)
	}
	if genericSites[0].Key.Function == genericSites[1].Key.Function {
		t.Errorf("generic instantiations share Function %q", genericSites[0].Key.Function)
	}
	if _, kind := allocid.Lookup(genericSites[0].Key, genericSites, func(s *flow.AllocSite) allocid.ID { return s.Key }); kind != allocid.JoinExact {
		t.Fatalf("disambiguated Lookup over generic sites = %s, want exact", kind)
	}
	pk := genericSites[0].Key.PositionKey()
	undisambiguated := allocid.ID{Package: pk.Package, File: pk.File, Line: pk.Line, Column: pk.Column, Kind: pk.Kind}
	if _, kind := allocid.Lookup(undisambiguated, genericSites, func(s *flow.AllocSite) allocid.ID { return s.Key }); kind != allocid.JoinAmbiguous {
		t.Fatalf("undisambiguated Lookup over generic sites = %s, want ambiguous", kind)
	}
}
