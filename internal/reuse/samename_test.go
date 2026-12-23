package reuse

import (
	"strings"
	"testing"

	"github.com/anicoll/alloy/internal/load"
	"github.com/anicoll/alloy/internal/reclaim"
)

// Zeroing is dropped only if the copy after the make reads the variable whose
// length was taken, not one that is spelled like it.
func TestZeroingIsKeptUnlessTheCopyIsOfTheMeasuredValue(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, decls, params, makeCopy string
		elided                        bool
	}{
		{"the same variable", "", "src []byte", "d := make([]byte, len(src)); copy(d, src)", true},
		{"a string", "", "src string", "d := make([]byte, len(src)); copy(d, src)", true},
		{"a constant", "const src = `abc`", "", "d := make([]byte, len(src)); copy(d, src)", true},
		{"parentheses", "", "src []byte", "d := make([]byte, len((src))); copy(d, (src))", true},
		{"the same field", "type t struct{ in struct{ b []byte } }", "x *t", "d := make([]byte, len(x.in.b)); copy(d, x.in.b)", true},
		{"a promoted field", "type in struct{ b []byte }\ntype t struct{ *in }", "x t", "d := make([]byte, len(x.b)); copy(d, x.b)", true},
		{"shadowed by the new variable", "", "d []byte", "d := make([]byte, len(d)); copy(d, d)", false},
		{"shadowed package variable", "var d = []byte{1, 2}", "", "d := make([]byte, len(d)); copy(d, d)", false},
		{"shadowed constant", "const d = `abc`", "", "d := make([]byte, len(d)); copy(d, d)", false},
		{"another field", "type t struct{ a, b []byte }", "x t", "d := make([]byte, len(x.a)); copy(d, x.b)", false},
		{"the same field of another variable", "type t struct{ b []byte }", "x, y t", "d := make([]byte, len(x.b)); copy(d, y.b)", false},
		{"a promoted field and the field it hides", "type in struct{ b []byte }\ntype t struct{ in; b []byte }", "x t", "d := make([]byte, len(x.b)); copy(d, x.in.b)", false},
		{"a call", "var turn int\nfunc next() []byte { turn++; return make([]byte, 5-turn%2) }", "", "d := make([]byte, len(next())); copy(d, next())", false},
		{"an element", "", "x [][]byte", "d := make([]byte, len(x[0])); copy(d, x[0])", false},
		{"part of it", "", "src []byte", "d := make([]byte, len(src)); copy(d, src[1:])", false},
		{"changed in between", "", "src []byte", "d := make([]byte, len(src)); src = src[:1]; copy(d, src)", false},
		{"declared again in between", "", "src []byte", "d := make([]byte, len(src)); { src := src[:1]; copy(d, src) }", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			src := "package main\n\n" + tc.decls + "\n\nvar sum int\n\nfunc use(b []byte) { for _, c := range b { sum += int(c) } }\n\nfunc f(" + tc.params + ") {\n\tfor i := 0; i < 3; i++ {\n\t\t" +
				strings.ReplaceAll(tc.makeCopy, "; ", "\n\t\t") + "\n\t\tuse(d)\n\t}\n}\n\nfunc main() {}\n\nfunc init() { _ = f }\n"
			dir := writeModule(t, src)
			prog, err := load.Load(load.Options{Dir: dir})
			if err != nil {
				t.Fatalf("%v\n%s", err, src)
			}
			res, err := Transform(prog.Packages, Options{Plans: reclaim.Build(prog, "test")})
			if err != nil {
				t.Fatal(err)
			}
			s := siteByVar(res, "d")
			if s == nil {
				t.Fatalf("no site in\n%s", src)
			}
			if s.ClearElided != tc.elided {
				t.Errorf("zeroing dropped: %v, want %v (%+v)\n%s", s.ClearElided, tc.elided, *s, src)
			}
			if !s.Transformed {
				t.Errorf("not rewritten: %+v", *s)
			}
		})
	}
}

// A blank slice field cannot be named, so its array is not kept.
func TestBlankFieldIsNotKept(t *testing.T) {
	t.Parallel()
	dir := writeModule(t, `package main

import "fmt"

type rec struct {
	_  []int
	n  int
	xs []int
	p  *int
}

func fill(x *rec, i int) { x.n = i }

func main() {
	for i := 0; i < 3; i++ {
		var x rec
		fill(&x, i)
		fmt.Println(x.n, len(x.xs))
	}
}
`)
	prog, err := load.Load(load.Options{Dir: dir})
	if err != nil {
		t.Fatal(err)
	}
	res, err := Transform(prog.Packages, Options{Typed: reclaim.Build(prog, "test")})
	if err != nil {
		t.Fatal(err)
	}
	if s := siteByVar(res, "x"); s == nil || !s.Transformed || len(s.RetainedFields) != 1 || s.RetainedFields[0] != "xs" {
		t.Fatalf("want a rewrite that keeps xs only: %+v", s)
	}
	if got, want := runProgram(t, dir, overlayFor(t, res)), runProgram(t, dir, ""); got != want {
		t.Errorf("rewritten output %q, stock %q", got, want)
	}
}
