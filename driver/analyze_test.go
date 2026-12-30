package driver

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/anicoll/alloy/check"
	"github.com/anicoll/alloy/diag"
	"github.com/anicoll/alloy/hir"
)

// An editor must still hear of the parse errors when the checker panics.
func TestAnalyzeSurvivesTheChecker(t *testing.T) {
	defer func() { checkProgram = check.Check }()
	checkProgram = func(*check.Input, *diag.List) *hir.Program { panic("boom") }
	file := filepath.Join(t.TempDir(), "main.alloy")
	a := Analyze(file, map[string][]byte{file: []byte("package main\n\nfunc main() {\n\tif { }\n}\n")})
	var got []string
	for _, d := range a.Diags {
		if d.Pos.File != file {
			t.Errorf("%s: %s", d.Pos, d.Msg)
		}
		got = append(got, d.Msg)
	}
	want := `expected condition, found "{"` + "\n" + "the compiler crashed on this file: boom"
	if s := strings.Join(got, "\n"); s != want {
		t.Errorf("got:\n%s\nwant:\n%s", s, want)
	}
}
