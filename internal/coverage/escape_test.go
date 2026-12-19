package coverage_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/coverage"
	"github.com/anicoll/alloy/internal/lifetime"
)

// TestParseEscapeDiagnosticsDeterministic pins classification of
// `go build -gcflags=-m` lines: package headers and unrelated notes
// are ignored; escape/leaking/no-escape/inline lines are classified.
func TestParseEscapeDiagnosticsDeterministic(t *testing.T) {
	input := `# example.com/golife/globalstore
./main.go:5:6: can inline build
./main.go:8:11: make([]byte, n) escapes to heap
./main.go:9:2: leaking param: b
./main.go:10:3: p does not escape
./main.go:12:2: some unrelated compiler note
not a diagnostic line
./main.go:16:14: inlining call to build
`
	diags, err := coverage.ParseEscapeDiagnostics(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	want := []coverage.EscapeDiagnostic{
		{File: "main.go", Line: 5, Col: 6, Kind: coverage.EscapeInline},
		{File: "main.go", Line: 8, Col: 11, Kind: coverage.EscapeHeap},
		{File: "main.go", Line: 9, Col: 2, Kind: coverage.EscapeLeaking},
		{File: "main.go", Line: 10, Col: 3, Kind: coverage.EscapeNoEscape},
		{File: "main.go", Line: 16, Col: 14, Kind: coverage.EscapeInline},
	}
	if len(diags) != len(want) {
		t.Fatalf("parsed %d diagnostics %+v, want %d", len(diags), diags, len(want))
	}
	for i, w := range want {
		g := diags[i]
		if g.File != w.File || g.Line != w.Line || g.Col != w.Col || g.Kind != w.Kind {
			t.Errorf("diag %d = %+v, want file=%s line=%d col=%d kind=%s", i, g, w.File, w.Line, w.Col, w.Kind)
		}
	}
}

func lineCol(t *testing.T, position string) (int, int) {
	t.Helper()
	parts := strings.Split(position, ":")
	if len(parts) < 3 {
		t.Fatalf("position %q has no file:line:col", position)
	}
	line, err1 := strconv.Atoi(parts[len(parts)-2])
	col, err2 := strconv.Atoi(parts[len(parts)-1])
	if err1 != nil || err2 != nil {
		t.Fatalf("position %q: %v %v", position, err1, err2)
	}
	return line, col
}

// TestCoverageAttributesEscapeDiagnostics validates exact-position
// attribution from a captured -gcflags=-m file into JSON site
// attributions, with unmatched diagnostics preserved in counts.
func TestCoverageAttributesEscapeDiagnostics(t *testing.T) {
	prog, analysis := loadFixture(t, "global_store")
	site := siteByDecision(t, analysis, lifetime.DecisionUnknown)
	line, col := lineCol(t, site.Position)

	escapePath := filepath.Join(t.TempDir(), "escape.txt")
	content := "./main.go:1:6: can inline build\n" +
		"./main.go:" + strconv.Itoa(line) + ":" + strconv.Itoa(col) + ": make([]byte, n) escapes to heap\n" +
		"./main.go:999:1: other escapes to heap\n"
	if err := os.WriteFile(escapePath, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	rep, err := coverage.BuildWithOptions(prog, "test", coverage.Options{EscapePath: escapePath})
	if err != nil {
		t.Fatal(err)
	}
	if rep.EscapeInfo == nil {
		t.Fatal("expected escape_info in report")
	}
	ei := rep.EscapeInfo
	if ei.Heap != 2 || ei.Inline != 1 || ei.Total != 3 {
		t.Fatalf("escape counts heap=%d inline=%d total=%d, want 2/1/3 (%+v)", ei.Heap, ei.Inline, ei.Total, ei)
	}
	if ei.Matched != 1 || ei.MatchedSites != 1 || ei.Unmatched != 2 {
		t.Fatalf("attribution matched=%d sites=%d unmatched=%d, want 1/1/2", ei.Matched, ei.MatchedSites, ei.Unmatched)
	}
	found := false
	for _, attr := range rep.SiteAttributions {
		if attr.ID != site.ID {
			continue
		}
		for _, msg := range attr.EscapeDiagnostics {
			if strings.Contains(msg, "escapes to heap") {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("site %s has no escape diagnostic in %+v", site.ID, rep.SiteAttributions)
	}
}

// TestCoverageEscapeAutoRunsCompiler validates end-to-end fusion:
// coverage with -escape=auto runs `go build -gcflags=-m` on the
// fixture and attributes at least one escapes-to-heap diagnostic.
func TestCoverageEscapeAutoRunsCompiler(t *testing.T) {
	prog, _ := loadFixture(t, "target_transfer")
	rep, err := coverage.BuildWithOptions(prog, "test", coverage.Options{EscapePath: "auto"})
	if err != nil {
		t.Fatal(err)
	}
	if rep.EscapeInfo == nil || rep.EscapeInfo.Heap == 0 {
		t.Fatalf("auto escape: %+v, want heap diagnostics", rep.EscapeInfo)
	}
	found := false
	for _, attr := range rep.SiteAttributions {
		for _, msg := range attr.EscapeDiagnostics {
			if strings.Contains(msg, "escapes to heap") {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("auto escape: no site attribution with escapes-to-heap in %+v", rep.SiteAttributions)
	}
}
