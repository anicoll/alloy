package parser

import (
	"testing"

	"github.com/anicoll/alloy/lang/diag"
)

// Code that isn't formatted may have a local type in the first column. That
// used to be taken for a missing "}". (A program in tests/run can't show it: it
// has to be formatted.)
func TestLocalTypeInFirstColumn(t *testing.T) {
	var d diag.List
	ParseFile("t.alloy", []byte("package main\n\nfunc main() {\ntype P struct {\nx int\n}\np := P{1}\n_ = p\n}\n\nfunc f() {}\n"), &d)
	if d.HasErrors() {
		t.Errorf("%v", d.Diags)
	}
}
