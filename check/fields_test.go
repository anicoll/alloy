package check

import (
	"strings"
	"testing"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/diag"
	"github.com/anicoll/alloy/parser"
)

func fieldsAccepts(t *testing.T, src string) {
	t.Helper()
	if _, errs := checkSrc(t, "t.alloy", program(src)); errs != "" {
		t.Errorf("rejected:\n%s\n---\n%s", src, errs)
	}
}

func fieldsRejects(t *testing.T, src string, wants ...string) {
	t.Helper()
	_, errs := checkSrc(t, "t.alloy", program(src))
	var got []string
	for _, l := range strings.Split(errs, "\n") {
		if _, msg, ok := strings.Cut(l, ": error: "); ok {
			got = append(got, msg)
		}
	}
	for _, want := range wants {
		if !strings.Contains(strings.Join(got, "\n"), want) {
			t.Errorf("%s\n--- want %q in:\n%s", src, want, errs)
		}
	}
}

func TestFieldsReadUnroll(t *testing.T) {
	fieldsAccepts(t, `type Inner struct { X int `+"`kv:\"x\"`"+` }
type U struct {
	Name string `+"`kv:\"name\"`"+`
	Age int
	In Inner
	secret string
}
func main() {
	u := U{Name: "a", Age: 3, In: Inner{X: 1}, secret: "s"}
	for f := range fields(u) { fmt.Println(f.name, f.tag, f.value) }
	p := &u
	for f := range fields(p) { fmt.Println(f.name, f.value) }
	fmt.Println(u.secret)
}`)
}

func TestFieldsConstruction(t *testing.T) {
	fieldsAccepts(t, `type Inner struct { X int }
type U struct { A int; B int; In Inner }
func fill[T any](v mut T) {
	for f := range fields(v) { f.value = f.value }
}
func main() {
	var u U
	for f := range fields(u) { f.value = f.value }
	fill(u.In)
	var v U
	fill(v)
	fmt.Println(u, v)
}`)
}

func TestFieldsGenericNested(t *testing.T) {
	fieldsAccepts(t, `type Inner struct { X int }
type U struct { Name string; In Inner }
func dump[T any](v T) {
	match v {
		in Inner => { s := ""; for g := range fields(in) { s += g.name }; fmt.Println(s) },
		_ => fmt.Println("other"),
	}
}
func main() {
	u := U{Name: "a", In: Inner{X: 1}}
	for f := range fields(u) { dump(f.value) }
}`)
}

func TestVariantsReadUnroll(t *testing.T) {
	fieldsAccepts(t, `type Shape enum { Circle(float64); Rect(float64, float64); Dot }
type Pl enum { One(float64); Two(float64, float64) }
func main() {
	s := Shape.Rect(1, 2)
	for f := range variants(s) { fmt.Println(f.name, f.tag) }
	p := &s
	for f := range variants(p) { fmt.Println(f.name) }
	t2 := Pl.Two(1.5, 2.5)
	for f := range variants(t2) { fmt.Println(f.name, f.value) }
}`)
}

func TestFieldsBreakContinueReturn(t *testing.T) {
	fieldsAccepts(t, `type U struct { A int; B int; C int }
func first(v U) int {
	for f := range fields(v) {
		if f.name == "B" { return f.value }
	}
	return 0
}
func main() {
	u := U{A: 1, B: 2, C: 3}
	n := 0
	for f := range fields(u) {
		if f.name == "B" { break }
		n++
	}
	for f := range fields(u) {
		if f.name == "B" { continue }
		n++
	}
outer:
	for f := range fields(u) {
		for { if f.name == "A" { break outer } }
	}
outer2:
	for f := range fields(u) {
		for { if f.name == "A" { continue outer2 } }
	}
	fmt.Println(n, first(u))
}`)
}

func TestFieldsMoveAndDropRead(t *testing.T) {
	fieldsAccepts(t, `type D struct { s string }
func (d mut D) drop() {}
func main() {
	d := D{s: "x"}
	for f := range fields(d) { fmt.Println(f.name, f.value) }
	u := structLike()
	_ = u
}
func structLike() int { return 1 }`)
	fieldsAccepts(t, `type U struct { Name string; Age int }
func main() {
	u := U{Name: "a", Age: 3}
	for f := range fields(u) {
		if f.name == "Name" { s := move(f.value); fmt.Println(s) }
	}
}`)
}

func TestFieldsMatchArmsOnEnumDispatch(t *testing.T) {
	// A match type arm for an enum type argument (Option[string] here)
	// selects statically, as SPEC 4.3 requires.
	fieldsAccepts(t, `type U struct { Nick Option[string]; Age int }
func put[T any](v mut T) {
	match v {
		s string => { s = "bob" },
		o Option[string] => { o = Some("n") },
		n int => { n = 7 },
		_ => {}
	}
}
func main() {
	var u U
	for f := range fields(u) { put(f.value) }
	fmt.Println(u)
}`)
}

func TestFieldsRoundDispatch(t *testing.T) {
	// A match on f.value inside the round branches on the concrete
	// field type (SPEC 4.3), with no helper call: scalar, Option and
	// struct-recursion arms all dispatch in the round.
	fieldsAccepts(t, `type Inner struct { X int }
type U struct { Name string; Age int; Nick Option[string]; In Inner }
func main() {
	u := U{Name: "a", Age: 3, Nick: Some("n"), In: Inner{X: 1}}
	for f := range fields(u) {
		match f.value {
			s string => fmt.Println(s),
			n int => fmt.Println(n),
			o Option[string] => fmt.Println(o),
			in Inner => { for g := range fields(in) { fmt.Println(g.name, g.value) } },
			_ => fmt.Println("other"),
		}
	}
}`)
	// Exhaustiveness is judged on the live arms: without _, the one
	// arm that matches in each round covers that round.
	fieldsAccepts(t, `type U struct { Name string; Age int }
func main() {
	u := U{Name: "a", Age: 3}
	for f := range fields(u) {
		match f.value {
			s string => fmt.Println(s),
			n int => fmt.Println(n),
		}
	}
}`)
	// A type pattern on an ordinary concrete local is still an error.
	fieldsRejects(t, `func main() { s := "x"; match s { v string => fmt.Println(v), _ => {} } }`,
		"a type pattern needs an interface value, not a string")
}

func TestFieldsRejects(t *testing.T) {
	fieldsRejects(t, `func main() { x := 3; for f := range fields(x) { fmt.Println(f.name) } }`,
		"fields needs a struct value, not int")
	fieldsRejects(t, `type U struct { A int }
func main() { u := U{A: 1}; for f := range variants(u) { fmt.Println(f.name) } }`,
		"variants needs an enum value, not U")
	fieldsRejects(t, `type U struct { A int }
func main() { u := U{A: 1}; x := fields(u); fmt.Println(x) }`,
		"fields may only be used in a range head")
	fieldsRejects(t, `type E enum { A }
func main() { e := E.A; for f := range variants(e) { f.value = f.value } }`,
		"variants: can't assign to f.value: a variants loop is read only")
	fieldsRejects(t, `type Mode enum { On; Off }
type NZ struct { M Mode; Name string }
func set(v mut NZ) { for f := range fields(v) { f.value = f.value } }
func main() { }`,
		"has no zero value, so a fields loop can't construct it")
	fieldsRejects(t, `type U struct { A int }
func main() { u := U{A: 1}; for i, f := range fields(u) { fmt.Println(i, f.name) } }`,
		"a fields loop gives one variable")
}

func TestFieldsSkippedFieldNoZero(t *testing.T) {
	in := library(t)
	var d diag.List
	dep := "package dep\n\ntype Mode enum { On; Off }\n\ntype W struct { Name string; mode Mode }\n\nfunc Make() W { return W{Name: \"a\", mode: Mode.On} }\n"
	main := "package main\n\nimport \"dep\"\n\nfunc set(v mut dep.W) { for f := range fields(v) { f.value = f.value } }\n\nfunc main() { set(dep.Make()) }\n"
	in.User["dep"] = []*ast.File{parser.ParseFile("dep.alloy", []byte(dep), &d)}
	in.User[""] = []*ast.File{parser.ParseFile("t.alloy", []byte(main), &d)}
	if d.HasErrors() {
		t.Fatalf("parse: %s", text(&d))
	}
	Check(in, &d)
	errs := text(&d)
	if !strings.Contains(errs, "the field mode is not in the loop and has no zero value") {
		t.Errorf("want skipped-field error, got:\n%s", errs)
	}
}
