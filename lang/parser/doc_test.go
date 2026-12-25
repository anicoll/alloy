package parser

import (
	"testing"

	"github.com/anicoll/alloy/lang/ast"
)

func TestDocAttached(t *testing.T) {
	f, d := parse(`package p

// Does the thing.
//
// Deprecated: use other instead.
func old() {}

func plain() {}

// A file-level note.
//
// Separated from the next declaration by a blank line.

type T struct {
	x int
}
`)
	if d.HasErrors() {
		t.Fatalf("parse errors: %v", d.Diags)
	}
	if len(f.Decls) != 3 {
		t.Fatalf("decls = %d, want 3", len(f.Decls))
	}
	old, ok := f.Decls[0].(*ast.FuncDecl)
	if !ok {
		t.Fatalf("decl 0 is %T, want *ast.FuncDecl", f.Decls[0])
	}
	if old.Doc != "Does the thing.\n\nDeprecated: use other instead." {
		t.Fatalf("old.Doc = %q", old.Doc)
	}
	if plain, ok := f.Decls[1].(*ast.FuncDecl); !ok || plain.Doc != "" {
		t.Fatalf("plain.Doc = %q (ok=%v), want empty", plain.Doc, ok)
	}
	ty, ok := f.Decls[2].(*ast.TypeDecl)
	if !ok || ty.Doc != "" {
		t.Fatalf("type Doc = %q (ok=%v), want empty: a blank line ends the block", ty.Doc, ok)
	}
}
