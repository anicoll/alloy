package effects_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/contract"
	"github.com/anicoll/alloy/internal/effects"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/load"
)

// copyXpkg copies the xpkg fixture modules into a temp dir so a test can
// edit them, and returns the root.
func copyXpkg(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(filepath.Dir(filepath.Dir(wd)), "testdata", "xpkg")
	dst := t.TempDir()
	err = filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func graphFor(t *testing.T, root, app string, scope load.Scope, flags ...string) *flow.Graph {
	t.Helper()
	prog, err := load.Load(load.Options{Dir: filepath.Join(root, app), Patterns: []string{"."}, Dependencies: true, BuildFlags: flags})
	if err != nil {
		t.Fatal(err)
	}
	prog.Scope = scope
	return flow.Build(prog)
}

func hits(s *effects.CacheStats) map[string]bool {
	m := map[string]bool{}
	for _, e := range s.Packages {
		m[e.Package] = e.Hit
	}
	return m
}

func jsonOf(t *testing.T, s effects.Summaries) string {
	t.Helper()
	byName := map[string]*effects.Summary{}
	for fn, sum := range s {
		byName[fn.String()] = sum
	}
	b, err := json.Marshal(byName)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestBottomUpSummariesEqualWholeProgramFixpoint(t *testing.T) {
	root := copyXpkg(t)
	for _, app := range []string{"app_borrow", "app_publish", "app_recursive", "app_shapes"} {
		g := graphFor(t, root, app, deps)
		want := jsonOf(t, effects.ComputeAll(g))
		got, _, err := effects.ComputeCached(g, effects.CacheConfig{ToolVersion: "t"})
		if err != nil {
			t.Fatal(err)
		}
		if jsonOf(t, got) != want {
			t.Errorf("%s: bottom-up summaries differ from the whole-program fixpoint", app)
		}
	}
}

func TestWarmRunHitsEverythingAndMatchesCold(t *testing.T) {
	root, cache := copyXpkg(t), t.TempDir()
	cfg := effects.CacheConfig{Dir: cache, ToolVersion: "t"}
	cold, cs, err := effects.ComputeCached(graphFor(t, root, "app_shapes", deps), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if cs.Hits != 0 || cs.Misses == 0 {
		t.Fatalf("cold: %+v", cs)
	}
	warm, ws, err := effects.ComputeCached(graphFor(t, root, "app_shapes", deps), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if ws.Misses != 0 || ws.Hits != cs.Misses {
		t.Errorf("warm: hits=%d misses=%d, want all %d hits", ws.Hits, ws.Misses, cs.Misses)
	}
	if jsonOf(t, warm) != jsonOf(t, cold) {
		t.Error("warm summaries differ from cold")
	}
}

func TestSourceChangeInvalidatesPackageAndDependentsOnly(t *testing.T) {
	root, cache := copyXpkg(t), t.TempDir()
	cfg := effects.CacheConfig{Dir: cache, ToolVersion: "t"}
	if _, _, err := effects.ComputeCached(graphFor(t, root, "app_borrow", deps), cfg); err != nil {
		t.Fatal(err)
	}
	// Make the borrowed argument escape: processor_ok.Consume now publishes it.
	f := filepath.Join(root, "processor_ok", "processor.go")
	src, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(src), "func Consume(data []byte) int { return int(data[0]) }", "var kept []byte\n\nfunc Consume(data []byte) int { kept = data; return int(data[0]) }", 1)
	if edited == string(src) {
		t.Fatal("fixture edit did not apply")
	}
	if err := os.WriteFile(f, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	g := graphFor(t, root, "app_borrow", deps)
	sums, st, err := effects.ComputeCached(g, cfg)
	if err != nil {
		t.Fatal(err)
	}
	h := hits(st)
	if h["example.com/processor_ok"] || h["example.com/app_borrow"] {
		t.Errorf("edited package or its dependent served stale: %v", h)
	}
	if !h["example.com/storage"] {
		t.Errorf("unrelated package should still hit: %v", h)
	}
	for fn, s := range sums {
		if fn.String() == "example.com/processor_ok.Consume" && !s.Params[0].Retained {
			t.Error("edited Consume still summarised as non-retaining")
		}
	}
}

func TestConfigurationChangesNeverShareEntries(t *testing.T) {
	root, cache := copyXpkg(t), t.TempDir()
	base := effects.CacheConfig{Dir: cache, ToolVersion: "1"}
	if _, _, err := effects.ComputeCached(graphFor(t, root, "app_borrow", deps), base); err != nil {
		t.Fatal(err)
	}
	for name, run := range map[string]func() (*effects.CacheStats, error){
		"alloy version": func() (*effects.CacheStats, error) {
			c := base
			c.ToolVersion = "2"
			_, st, err := effects.ComputeCached(graphFor(t, root, "app_borrow", deps), c)
			return st, err
		},
		"contract configuration": func() (*effects.CacheStats, error) {
			c := base
			c.Contracts = "io-no-retain"
			_, st, err := effects.ComputeCached(graphFor(t, root, "app_borrow", deps), c)
			return st, err
		},
		"build tags": func() (*effects.CacheStats, error) {
			_, st, err := effects.ComputeCached(graphFor(t, root, "app_borrow", deps, "-tags=extra"), base)
			return st, err
		},
	} {
		st, err := run()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if st.Hits != 0 {
			t.Errorf("%s: %d entries reused across a configuration change", name, st.Hits)
		}
	}
}

func TestEntriesAreSharedAcrossApplicationsAndExtendedOnDemand(t *testing.T) {
	root, cache := copyXpkg(t), t.TempDir()
	cfg := effects.CacheConfig{Dir: cache, ToolVersion: "t"}
	// app_borrow reaches storage.Build only; app_shapes needs more of storage.
	if _, _, err := effects.ComputeCached(graphFor(t, root, "app_borrow", deps), cfg); err != nil {
		t.Fatal(err)
	}
	_, st, err := effects.ComputeCached(graphFor(t, root, "app_shapes", deps), cfg)
	if err != nil {
		t.Fatal(err)
	}
	var reason string
	for _, e := range st.Packages {
		if e.Package == "example.com/storage" {
			reason = e.Reason
			if e.Hit {
				t.Error("entry lacking functions the second application needs must not be a hit")
			}
		}
	}
	if reason != "incomplete" {
		t.Errorf("storage miss reason = %q, want incomplete", reason)
	}
	// The extended entry now serves both applications.
	for _, app := range []string{"app_borrow", "app_shapes"} {
		_, st, err := effects.ComputeCached(graphFor(t, root, app, deps), cfg)
		if err != nil {
			t.Fatal(err)
		}
		if !hits(st)["example.com/storage"] {
			t.Errorf("%s: extended storage entry not reused: %v", app, hits(st))
		}
	}
}

func TestCorruptEntryIsAMissAndIsRepaired(t *testing.T) {
	root, cache := copyXpkg(t), t.TempDir()
	cfg := effects.CacheConfig{Dir: cache, ToolVersion: "t"}
	_, cold, err := effects.ComputeCached(graphFor(t, root, "app_borrow", deps), cfg)
	if err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(cache, "*.json"))
	if len(files) == 0 {
		t.Fatal("no cache entries written")
	}
	for _, f := range files {
		if err := os.WriteFile(f, []byte("{not json"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	_, st, err := effects.ComputeCached(graphFor(t, root, "app_borrow", deps), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if st.Hits != 0 || st.Misses != cold.Misses {
		t.Errorf("corrupt entries served: %+v", st)
	}
	_, st, _ = effects.ComputeCached(graphFor(t, root, "app_borrow", deps), cfg)
	if st.Misses != 0 {
		t.Errorf("entries not repaired: %+v", st)
	}
}

func TestFunctionLimitBypassesTheCache(t *testing.T) {
	root, cache := copyXpkg(t), t.TempDir()
	cfg := effects.CacheConfig{Dir: cache, ToolVersion: "t"}
	_, st, err := effects.ComputeCached(graphFor(t, root, "app_borrow", load.Scope{Mode: load.ScopeAll, MaxFunctions: 3}), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if st.Bypassed == "" || len(st.Widened) == 0 {
		t.Errorf("limit hit not reported: %+v", st)
	}
	if files, _ := filepath.Glob(filepath.Join(cache, "*.json")); len(files) != 0 {
		t.Errorf("limited run wrote %d cache entries", len(files))
	}
}

func TestContractConfigurationIsPartOfTheCacheKey(t *testing.T) {
	root, cache := copyXpkg(t), t.TempDir()
	cfg := effects.CacheConfig{Dir: cache, ToolVersion: "t"}
	if _, _, err := effects.ComputeCached(graphFor(t, root, "app_borrow", deps), cfg); err != nil {
		t.Fatal(err)
	}
	g := graphFor(t, root, "app_borrow", deps)
	g.Prog.Contracts = contract.Builtin()
	_, st, err := effects.ComputeCached(g, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if st.Hits != 0 {
		t.Errorf("%d entries computed without contracts were reused under the builtin contracts", st.Hits)
	}
}
