package driver

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Which boxes and closure environments opt/frame.go takes off the heap, and
// which must stay because they can outlive the function or the round.
func TestFrame(t *testing.T) {
	const head = `package main

type P struct { x int; next Option[*P] }

func bump(p mut P) { p.x++ }
func read(p P) int { return p.x }
func eat(p own *P) int { return p.x }
func setBox(p mut *P) { p = &P{x: 1, next: None} }
func use(f func(int) int) int { return f(1) }
func eatFunc(f own func(int) int) int { return use(f) }
func keepFunc(fs mut []func(int) int, f own func(int) int) { fs.append(f) }

`
	for _, c := range []struct {
		name, src string
		heap      int // allocations left in f
	}{
		{"read and changed", `func f(n int) int { p := &P{x: n, next: None}; p.x += 1; bump(p); return read(p) }`, 0},
		{"moved to another local", `func f(n int) int { p := box(n); q := p; return *q }`, 0},
		{"moved on one path", `func f(n int) int { p := box(n); if n > 1 { q := p; return *q }; return 0 }`, 0},
		{"content moved out", `func f(n int) P { p := &P{x: n, next: None}; return *p }`, 0},
		{"one per round", `func f(n int) int { s := 0; for i := 0; i < n; i++ { p := box(i); if i == 3 { continue }; s += *p }; return s }`, 0},
		{"lent to tasks", `func f(n int) int { p := box(n); a := atomic(0); scope { go func() { a.add(*p) }() }; return 1 }`, 0},
		{"returned", `func f(n int) *int { p := box(n); return p }`, 1},
		{"in a struct", `func f(n int) int { p := &P{x: n, next: None}; q := P{x: 1, next: Some(p)}; return q.x }`, 1},
		{"in a list", `func f(n int) int { p := box(n); xs := []*int{}; xs.append(p); return *xs[0] }`, 1},
		{"sent", `func f(c chan *int) { p := box(1); c <- p }`, 1},
		{"taken by a call", `func f(n int) int { p := &P{x: n, next: None}; return eat(p) }`, 1},
		{"owner lent exclusively", `func f(n int) int { p := &P{x: n, next: None}; setBox(p); return p.x }`, 1},
		{"captured by an own closure", `func f(n int) func(int) int { p := box(n); return own func(x int) int { return x + *p } }`, 2},
		{"moved into a task", `func f(n int) int { p := &P{x: n, next: None}; t := go eat(p); return t.wait() }`, 1},
		{"two alive in a loop", `func f(n int) int { a := box(0); for i := 0; i < n; i++ { b := box(i); a = b }; return *a }`, 2},
		{"too large", `func f(n int) int { p := box([40]int{}); p[0] = n; return p[0] }`, 1},
		{"large and recursive", `func f(n int) int { p := box([9]int{}); if n > 0 { p[1] = f(n - 1) }; return p[1] }`, 1},
		{"large and recursive through a func value", `type R struct { f func(R, int) int }; func f(e R, n int) int { p := box([9]int{}); if n > 0 { p[1] = e.f(e, n - 1) }; return p[1] }; func start() int { return f(R{f: f}, 3) }`, 1},
		{"large and recursive through an interface", `type V interface { visit(vs []V, n int) int }; type A struct { k int }; func (a A) visit(vs []V, n int) int { return f(vs, n - 1) + a.k }; func f(vs []V, n int) int { p := box([9]int{}); if n > 0 { p[1] = vs[0].visit(vs, n) }; return p[1] }; func start() int { return f([]V{A{k: 1}}, 3) }`, 1},
		{"small and recursive", `func f(n int) int { p := box(n); if n > 0 { *p += f(n - 1) }; return *p }`, 0},

		{"closure called", `func f(n int) int { g := own func(x int) int { return x + n }; return g(1) + use(g) }`, 0},
		{"closure eaten", `func f(n int) int { g := own func(x int) int { return x + n }; return eatFunc(g) }`, 0},
		{"closure kept", `func f(fs mut []func(int) int, n int) { g := own func(x int) int { return x + n }; keepFunc(fs, g) }`, 1},
		{"closure returned", `func f(n int) func(int) int { g := own func(x int) int { return x + n }; return g }`, 1},
		{"closure in a task", `func f(n int) int { g := own func(x int) int { return x + n }; t := go eatFunc(g); return t.wait() }`, 1},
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
			// Boxes and environments, not lists or tasks.
			if n := len(regexp.MustCompile(`= mem_alloc\[.*\]\(1\)\n`).FindAllString(body, -1)); n != c.heap {
				t.Errorf("%d blocks on the heap, want %d\n%s", n, c.heap, body)
			}
		})
	}
}
