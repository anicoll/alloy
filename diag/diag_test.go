package diag

import (
	"strings"
	"testing"

	"github.com/anicoll/alloy/ast"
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

func TestNoControlCharactersReachTheTerminal(t *testing.T) {
	var l List
	l.Source = func(string) ([]byte, bool) { return []byte("\tx := \"\x1b]0;t\x07\u202e\" + 1\r\n"), true }
	l.Errorf(ast.Pos{File: "a\x1b.alloy", Line: 1, Col: 14}, "bad \x1b[2K").Help = "see \x9b \u009b"
	var b strings.Builder
	l.Print(&b)
	out := b.String()
	if strings.ContainsAny(out, "\x1b\x07\r\u202e\u009b") || strings.Contains(out, "\x9b ") {
		t.Errorf("control characters in %q", out)
	}
	// The tab stays, and the caret is under the column of the escaped line.
	want := "    \tx := \"\\x1b]0;t\\x07\\u202e\" + 1\n    \t" + strings.Repeat(" ", len("x := \"\\x1b]0;t\\x07")) + "^\n"
	if !strings.Contains(out, want) {
		t.Errorf("got %q, want %q in it", out, want)
	}
}
