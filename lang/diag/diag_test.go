package diag

import (
	"strings"
	"testing"

	"github.com/anicoll/alloy/lang/ast"
)

func TestWarnfDoesNotFailAndDedupes(t *testing.T) {
	var l List
	l.Source = func(string) ([]byte, bool) { return []byte("old()\n"), true }
	pos := ast.Pos{File: "t.alloy", Line: 1, Col: 1}
	l.Warnf(pos, "%s is deprecated: use the new one", "old")
	l.Warnf(pos, "%s is deprecated: use the new one", "old")
	l.Warnf(ast.Pos{File: "t.alloy", Line: 2, Col: 1}, "another warning")
	if l.HasErrors() {
		t.Fatal("warnings must not count as errors")
	}
	if !l.HasWarnings() || len(l.Warnings) != 2 {
		t.Fatalf("warnings = %+v, want 2 distinct", l.Warnings)
	}
	var b strings.Builder
	l.PrintWarnings(&b)
	if !strings.Contains(b.String(), "t.alloy:1:1: warning: old is deprecated") {
		t.Fatalf("PrintWarnings:\n%s", b.String())
	}
	if strings.Contains(b.String(), "error:") {
		t.Fatalf("warnings printed as errors:\n%s", b.String())
	}
}
