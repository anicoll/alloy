package check

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// TestDump prints the HIR of ALLOY_DUMP=file.alloy (only functions whose symbol
// contains ALLOY_FUNC): go test ./check -run TestDump -v
func TestDump(t *testing.T) {
	path := os.Getenv("ALLOY_DUMP")
	if path == "" {
		t.Skip("ALLOY_DUMP not set")
	}
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	p, errs := checkSrc(t, path, string(src))
	fmt.Print(errs)
	if p != nil {
		for _, f := range p.Funcs {
			if strings.Contains(f.Sym, os.Getenv("ALLOY_FUNC")) {
				DumpFunc(f, os.Stdout)
			}
		}
	}
}

// TestDesugar compares the HIR of testdata/desugar.alloy with the recorded one.
// ALLOY_UPDATE=1 records it anew.
func TestDesugar(t *testing.T) {
	src, err := os.ReadFile("testdata/desugar.alloy")
	if err != nil {
		t.Fatal(err)
	}
	var out [2]string
	for i := range out {
		p, errs := checkSrc(t, "desugar.alloy", string(src))
		if errs != "" {
			t.Fatal(errs)
		}
		var b strings.Builder
		for _, f := range p.Funcs {
			if strings.HasPrefix(f.Sym, "main.") {
				DumpFunc(f, &b)
			}
		}
		out[i] = b.String()
	}
	if out[0] != out[1] {
		t.Error("two runs give different HIR")
	}
	if os.Getenv("ALLOY_UPDATE") != "" {
		if err := os.WriteFile("testdata/desugar.hir", []byte(out[0]), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, _ := os.ReadFile("testdata/desugar.hir")
	g, w := strings.Split(out[0], "\n"), strings.Split(string(want), "\n")
	for i := range g {
		if i >= len(w) || g[i] != w[i] {
			t.Fatalf("desugar.hir:%d: got %s (ALLOY_UPDATE=1 records the new HIR)", i+1, g[i])
		}
	}
	if len(g) != len(w) {
		t.Fatal("desugar.hir has more lines than the new HIR")
	}
}
