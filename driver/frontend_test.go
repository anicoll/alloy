package driver

import (
	"slices"
	"testing"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/check"
)

func TestScanImports(t *testing.T) {
	for _, c := range []struct {
		src  string
		want []string
		ok   bool
	}{
		{"package main\n\nfunc main() {}\n", nil, true},
		{"package main\n\nimport \"fmt\"\n\nfunc main() {}\n", []string{"fmt"}, true},
		{"package main\n\nimport (\n\t\"fmt\"\n\ts \"strings\"\n)\n", []string{"fmt", "strings"}, true},
		{"package main\n\nimport (\n\t\"fmt\" // comment with a \"quoted\" word\n)\n", []string{"fmt"}, true},
		{"package main\n\nimport (\n\t\"fmt\"\n", []string{"fmt"}, false},
		{"package main\n\nimport \"compress/flate\"\n\nfunc main() {}\n", []string{"compress/flate"}, true},
		{"package main\n\n// import \"notreal\"\nfunc main() {}\n", nil, true},
	} {
		got, ok := scanImports([]byte(c.src))
		if ok != c.ok {
			t.Errorf("scanImports(%q): ok %v, want %v", c.src, ok, c.ok)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("scanImports(%q): got %v, want %v", c.src, got, c.want)
		}
	}
}

// stdNames names every std package without parsing any of them: the
// checker's missing-import hint depends on it for packages the
// program does not import.
func TestStdNames(t *testing.T) {
	names := stdNames(nil)
	for _, want := range []string{"strings", "compress/flate", "http"} {
		if !names[want] {
			t.Errorf("stdNames missing %q", want)
		}
	}
	for _, unwanted := range []string{"prelude", "bogus", "fmt"} {
		if names[unwanted] {
			t.Errorf("stdNames has unwanted %q", unwanted)
		}
	}
}

// neededStd follows imports of user files into std, and std's own imports
// in turn, without parsing the packages it is not given.
func TestNeededStd(t *testing.T) {
	l := &loader{in: check.Input{User: map[string][]*ast.File{
		"": {{Imports: []*ast.Import{{Path: "compress/flate"}, {Path: "example.com/mod"}}}},
	}}}
	got := l.neededStd()
	if got == nil {
		t.Fatal("neededStd returned nil: std imports not scannable")
	}
	for _, want := range []string{"compress/flate", "io"} {
		if !got[want] {
			t.Errorf("neededStd missing %q (got %v)", want, got)
		}
	}
	for _, unwanted := range []string{"net", "example.com/mod"} {
		if got[unwanted] {
			t.Errorf("neededStd has unwanted %q (got %v)", unwanted, got)
		}
	}
	// A program importing nothing needs no std package but the prelude.
	l.in.User = map[string][]*ast.File{"": {{}}}
	if got := l.neededStd(); len(got) != 0 {
		t.Errorf("neededStd for no imports: got %v, want empty", got)
	}
}
