package coverage

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/lifetime"
	"github.com/anicoll/alloy/internal/load"
)

// #92 FM-001: the legacy engine that coverage -transform uses accepted
// `defer show(buf)`, which runs after the buffer is reused, and counted the
// corrupting rewrite as a transformed site.
func TestCoverageTransformDoesNotCountDeferredUse(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("testdata", "audit", "fm001_defer", "main.go"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module auditcase\n\ngo 1.22\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), src, 0o644); err != nil {
		t.Fatal(err)
	}
	prog, err := load.Load(load.Options{Dir: dir, Patterns: []string{"."}})
	if err != nil {
		t.Fatal(err)
	}
	ctx := analysis.Build(prog)
	got, err := transformedPositionsWith(ctx, lifetime.AnalyseWith(ctx, "test"), "test", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("a buffer used by defer must not count as transformed: %v", got)
	}
}
