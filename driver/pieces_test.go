package driver

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Where the parts that strings.Split and Fields return become views of the
// string (own/pieces.go), and where they must stay copies.
func TestLentPieces(t *testing.T) {
	const head = `package main

import "strings"

type Rec struct { parts []string }

func eat(p own []string) int { return len(p) }

func swap1(p mut []string) { p[0] = "x" }

func pick(p []string) &string { return p[0] }

func push(s mut string) int { s += "x"; return 1 }

`
	for _, c := range []struct {
		name, src string
		lent      int
	}{
		{"read", `func f(s string) int { p := strings.Split(s, ","); return len(p) + len(p[0]) }`, 1},
		{"SplitN", `func f(s string) int { p := strings.SplitN(s, ",", 2); return len(p[0]) }`, 1},
		{"range", `func f(s string) int {
	n := 0
	for _, l := range strings.Split(s, "\n") { for _, w := range strings.Fields(l) { n += len(w) } }
	return n
}`, 2},
		{"elements cloned", `func f(s string, out mut []string) { for _, w := range strings.Fields(s) { out.append(w.clone()) } }`, 1},
		{"borrowed through a call", `func f(s string) int { p := strings.Fields(s); return len(pick(p)) }`, 1},
		{"part of a part", `func f(s string) int { p := strings.Fields(s); q := strings.Split(p[0], ":"); return len(q[0]) }`, 2},
		{"source changes later", `func f(s mut string) int {
	p := strings.Fields(s)
	n := len(p[0])
	s += "x"
	return n
}`, 1},

		{"list returned", `func f(s string) []string { return strings.Fields(s) }`, 0},
		{"list returned from a variable", `func f(s string) []string { p := strings.Fields(s); return p }`, 0},
		{"list given away", `func f(s string) int { p := strings.Fields(s); return eat(p) }`, 0},
		{"list stored", `func f(s string) Rec { p := strings.Fields(s); return Rec{parts: p} }`, 0},
		{"list stored in a list", `func f(s string, out mut [][]string) { p := strings.Fields(s); out.append(p) }`, 0},
		{"element taken by pop", `func f(s string) string { p := strings.Fields(s); return p.pop().unwrap() }`, 0},
		{"element taken by remove", `func f(s string) string { p := strings.Fields(s); return p.remove(0) }`, 0},
		{"element taken by replace", `func f(s string) string { p := strings.Fields(s); return replace(p[0], "") }`, 0},
		{"elements taken by a loop", `func f(s string, out mut []string) { p := strings.Fields(s); for _, w := range move(p) { out.append(w) } }`, 0},
		{"element written", `func f(s string) int { p := strings.Fields(s); p[0] = "x"; return len(p[0]) }`, 0},
		{"element grows", `func f(s string) int { p := strings.Fields(s); p[0] += "x"; return len(p[0]) }`, 0},
		{"lent mutably", `func f(s string) int { p := strings.Fields(s); swap1(p); return len(p[0]) }`, 0},
		{"sorted", `func f(s string) int { p := strings.Fields(s); p.sort(); return len(p[0]) }`, 0},
		{"assigned twice", `func f(s string, t string) int {
	p := strings.Fields(s)
	if len(p) > 1 { p = strings.Fields(t) }
	return len(p[0])
}`, 0},
		{"source changes before the last use", `func f(s mut string) int {
	p := strings.Fields(s)
	s += "x"
	return len(p[0])
}`, 0},
		{"source changes while a part is borrowed", `func f(s mut string) int {
	p := strings.Fields(s)
	w := p[0]
	push(s)
	return len(w)
}`, 0},
		{"source changes on one path", `func f(s mut string, c bool) int {
	p := strings.Fields(s)
	if c { s = "" }
	return len(p[0])
}`, 0},
		{"source changes in the loop", `func f(s mut string) int {
	n := 0
	for _, w := range strings.Fields(s) { n += len(w); s += "x" }
	return n
}`, 0},
		{"source moved", `func f(s own string, out mut []string) int {
	p := strings.Fields(s)
	out.append(s)
	return len(p[0])
}`, 0},
		{"source in a narrower block", `func f(c string) int {
	var p []string
	{ s := c + "x"; p = strings.Fields(s) }
	return len(p[0])
}`, 0},
		{"source is a list element that goes away", `func f(l mut []string) int {
	p := strings.Fields(l[0])
	_ = l.pop()
	return len(p[0])
}`, 0},
		// The clone at the last use of the list must not become a move of it.
		{"list cloned at its last use", `func f(s string) []string { p := strings.Fields(s); q := p.clone(); return q }`, 1},
		{"list cloned and changed", `func f(s string) int { p := strings.Fields(s); q := p.clone(); q[0] += "x"; return len(q[0]) }`, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "p.alloy")
			if err := os.WriteFile(file, []byte(head+c.src+"\n\nfunc main() { g := f; _ = g }\n"), 0o644); err != nil {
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
			if n := strings.Count(body, ", true)"); n != c.lent {
				t.Errorf("%d lists of views, want %d\n%s", n, c.lent, body)
			}
			if c.name == "list cloned at its last use" && !strings.Contains(body, "clone$") {
				t.Errorf("the clone is gone\n%s", body)
			}
		})
	}
}
