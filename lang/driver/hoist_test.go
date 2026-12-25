package driver

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Which loops get a view of c[i] made in front of them (opt/hoist.go), and
// which must not because the row can change.
func TestHoist(t *testing.T) {
	const head = "package main\n\nfunc bump(x mut int) { x++ }\n\nfunc grow(c mut [][]int) { c.append([]int{1}) }\n\n"
	for _, c := range []struct {
		name, src string
		views     int
	}{
		{"two rows", `func f(b [][]int, c mut [][]int, i int, k int) {
	for j := 0; j < 9; j++ { c[i][j] += b[k][j] }
}`, 2},
		{"field list", `type G struct { w int; cells []int }
func f(g mut G) {
	for j := 0; j < 9; j++ { g.cells[j] += g.w }
}`, 1},
		{"row replaced", `func f(c mut [][]int, i int) {
	for j := 0; j < 9; j++ { c[i][j] += 1; c[i] = []int{j} }
}`, 0},
		{"another row replaced", `func f(c mut [][]int, i int, k int) {
	for j := 0; j < 9; j++ { c[i][j] += 1; c[k] = []int{j} }
}`, 0},
		{"row grows", `func f(c mut [][]int, i int) {
	for j := 0; j < 9; j++ { c[i][j] += 1; c[i].append(j) }
}`, 0},
		{"list grows", `func f(c mut [][]int, i int) {
	for j := 0; j < 9; j++ { c[i][j] += 1; grow(c) }
}`, 0},
		{"index changes", `func f(c mut [][]int, n int) {
	i := n
	for j := 0; j < 9; j++ { c[i][j] += 1; i++ }
}`, 0},
		{"index changes behind a borrow", `func f(c mut [][]int, n int) {
	i := n
	for j := 0; j < 9; j++ { c[i][j] += 1; bump(i) }
}`, 0},
		{"row next to it", `func f(c mut [][]int, b [][]int, i int, n int) {
	for j := 0; j < n; j++ { c[i][j] = b[i-1][j] + b[i+1][j] }
}`, 3},
		{"row computed in steps", `func f(b [][]int, i int, k int) int {
	s := 0
	for j := 0; j < 9; j++ { at := i * 2; s += b[(at + k) % 7][j] }
	return s
}`, 1},
		{"computed row replaced", `func f(c mut [][]int, i int) {
	for j := 0; j < 9; j++ { c[i+1][j] += 1; c[i] = []int{j} }
}`, 0},
		{"row computed from the counter", `func f(b [][]int, n int) int {
	s := 0
	for j := 0; j < 9; j++ { s += b[n-j][j] }
	return s
}`, 0},
		{"row computed from what changes", `func f(b [][]int, n int) int {
	s := 0
	i := n
	for j := 0; j < 9; j++ { s += b[i-1][j]; i = s }
	return s
}`, 0},
		{"row number changes after it is set", `func f(b [][]int, n int) int {
	s := 0
	for j := 0; j < 9; j++ { at := n + 1; at -= j; s += b[at][j] }
	return s
}`, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, "p.alloy")
			main := "\n\nfunc main() { g := f; _ = g }\n"
			if err := os.WriteFile(file, []byte(head+c.src+main), 0o644); err != nil {
				t.Fatal(err)
			}
			var out, errs bytes.Buffer
			if err := Build(Options{Input: file, Opt: 3, Emit: "mir-opt", noVersion: true, Stdout: &out, Stderr: &errs}); err != nil {
				t.Fatalf("%v\n%s", err, errs.String())
			}
			text := out.String()
			_, body, ok := strings.Cut(text, "fn main.f(")
			if !ok {
				t.Fatal("f was not kept")
			}
			body, _, _ = strings.Cut(body, "\n}")
			if n := len(regexp.MustCompile(`= &\(\*_\d+\)[.\[]`).FindAllString(body, -1)); n != c.views {
				t.Errorf("%d views, want %d\n%s", n, c.views, body)
			}
		})
	}
}
