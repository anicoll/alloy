package reuse_test

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/tools/go/packages"

	"github.com/anicoll/alloy/internal/reuse"
)

// TestGotoLoopIsRejectedByName: a loop built with goto has no for statement
// to list its allocations from, and used to leave no site at all (CF-003,
// issue #121).
func TestGotoLoopIsRejectedByName(t *testing.T) {
	dir := t.TempDir()
	for name, src := range map[string]string{
		"go.mod": "module example.com/g\n\ngo 1.23\n",
		"main.go": `package main

func main() {
	i := 0
loop:
	buf := make([]byte, 64)
	buf[0] = 1
	i++
	if i < 3 {
		goto loop
	}
	for j := 0; j < 3; j++ {
		in := make([]byte, 64)
		in[0] = 1
	}
}
`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pkgs, err := packages.Load(&packages.Config{Mode: packages.LoadAllSyntax, Dir: dir}, ".")
	if err != nil {
		t.Fatal(err)
	}
	res, err := reuse.Transform(pkgs, reuse.Options{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, s := range res.Sites {
		if s.Transformed {
			t.Errorf("%s transformed in a goto function", s.Var)
		}
		got[s.Var] += s.Reason
	}
	want := "function contains goto"
	if len(res.Sites) != 2 || got["buf"] != want || got["in"] != want {
		t.Errorf("sites = %+v, want buf and in each rejected once", res.Sites)
	}
}
