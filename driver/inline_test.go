package driver

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Which calls in a loop opt/inline.go replaces by a copy of the callee.
func TestInline(t *testing.T) {
	const head = `package main

type Grid struct { w int; cells []int; names []string }

func (g Grid) at(x int, y int) int { return g.cells[y*g.w+x] }
func (g mut Grid) set(x int, y int, v int) { g.cells[y*g.w+x] = v }

`
	for _, c := range []struct {
		name, src string
		call      string
		copied    bool
	}{
		{"a check inside", `func f(g Grid, n int) int { s := 0; for i := 0; i < n; i++ { s += g.at(i, 1) }; return s }`, "Grid.at", true},
		{"a store through the only borrow", `func f(g mut Grid, n int) { for i := 0; i < n; i++ { g.set(i, 1, i) } }`, "Grid.set", true},
		{"an index", `func h(i int, k int) int { return i * k }
func f(xs []int, n int) int { s := 0; for i := 0; i < n; i++ { s += xs[h(i, 3)] }; return s }`, "h", true},
		{"through another function", `func h(g Grid, i int) int { return g.at(i, 0) + g.at(i, 1) }
func f(g Grid, n int) int { s := 0; for i := 0; i < n; i++ { s += h(g, i) }; return s }`, "h", true},
		{"early return", `func h(xs []int, i int) Option[int] { if i > 5 { return None }; return Some(xs[i]) }
func f(xs []int, n int) Option[int] { s := 0; for i := 0; i < n; i++ { s += h(xs, i)? }; return Some(s) }`, "h", true},
		// LLVM's inliner marks a and b as separate, and we would not.
		{"a store beside another borrow", `func h(a mut Grid, b Grid, i int) { a.cells[i] = b.cells[i]; a.w = b.w }
func f(a mut Grid, b Grid, n int) { for i := 0; i < n; i++ { h(a, b, i) } }`, "h", false},
		{"not in a loop", `func f(g Grid, n int) int { t := make([]int, n); return g.at(n, 1) + len(t) }`, "Grid.at", false},
		{"nothing to gain", `func h(a float64) float64 { return a * a }
func f(n int) float64 { s := 0.0; for _ := range n { s += h(s) }; return s }`, "h", false},
		{"recursive", `func h(xs []int, i int) int { if i == 0 { return xs[0] }; return h(xs, i - 1) + xs[i] }
func f(xs []int, n int) int { s := 0; for i := 0; i < n; i++ { s += h(xs, i) }; return s }`, "h", false},
		{"a loop", `func h(xs []int, i int) int { s := i; for _, x := range xs { s += x*xs[i] }; return s }
func f(xs []int, n int) int { s := 0; for i := 0; i < n; i++ { s += h(xs, i) }; return s }`, "h", false},
		{"a defer", `func h(xs mut []int, i int) int { defer xs.append(i); return xs[i] }
func f(xs mut []int, n int) int { s := 0; for i := 0; i < n; i++ { s += h(xs, i) }; return s }`, "h", false},
		{"a drop", `func h(g Grid, i int) int { t := make([]int, i); return len(t) + g.cells[i] }
func f(g Grid, n int) int { s := 0; for i := 0; i < n; i++ { s += h(g, i) }; return s }`, "h", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "p.alloy")
			main := "\n\nfunc main() { g := f; _ = g }\n"
			if err := os.WriteFile(file, []byte(head+strings.ReplaceAll(c.src, "; ", "\n")+main), 0o644); err != nil {
				t.Fatal(err)
			}
			var out, errs bytes.Buffer
			if err := Build(Options{Input: file, Opt: 3, Emit: "mir-opt", Stdout: &out, Stderr: &errs}); err != nil {
				t.Fatalf("%v\n%s", err, errs.String())
			}
			_, body, ok := strings.Cut(out.String(), "fn main.f(")
			if !ok {
				t.Fatal("f was not kept")
			}
			body, _, _ = strings.Cut(body, "\n}")
			if copied := !strings.Contains(body, "main."+c.call+"("); copied != c.copied {
				t.Errorf("copied: %v, want %v\n%s", copied, c.copied, body)
			}
		})
	}
}

// The checks inside at and set all go from the fast copy of the loop.
func TestInlineThenVersion(t *testing.T) {
	const src = `package main

type Grid struct { w int
	cells []int }

func (g Grid) at(x int, y int) int { return g.cells[y*g.w+x] }
func (g mut Grid) set(x int, y int, v int) { g.cells[y*g.w+x] = v }

func f(a Grid, b mut Grid, y int) {
	for x := 1; x < a.w-1; x++ {
		b.set(x, y, a.at(x-1, y) + a.at(x+1, y) + a.at(x, y+1))
	}
}

func main() { g := f
	_ = g }
`
	file := filepath.Join(t.TempDir(), "p.alloy")
	if err := os.WriteFile(file, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	if err := Build(Options{Input: file, Opt: 3, Emit: "mir-opt", Stdout: &out, Stderr: &errs}); err != nil {
		t.Fatalf("%v\n%s", err, errs.String())
	}
	_, body, _ := strings.Cut(out.String(), "fn main.f(")
	body, _, _ = strings.Cut(body, "\n}")
	loops := strings.Split(body, "// loop\n")
	if len(loops) != 3 || !strings.Contains(loops[1], "check ") || strings.Contains(loops[2], "check ") {
		t.Errorf("want a loop with checks and then one without:\n%s", body)
	}
}
