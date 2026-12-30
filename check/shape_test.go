package check

import (
	"strings"
	"testing"
)

func TestShapePatternErrors(t *testing.T) {
	const kind = `type S struct { A int }
func kind[T any](v T) int {
	match v {
		_ struct => { return 1 }
	}
}
`
	// The call that chose the type, when there is no field to name.
	fieldsRejects(t, kind+`func main() { fmt.Println(kind(1.5)) }`, "kind: no arm takes a float64")
	// A struct with nothing to go over here isn't one to fill in.
	if _, errs := checkSrc(t, "t.alloy", `package main
import "strings"
`+kind+`func main() { var b strings.Builder; _ = kind(b) }`); !strings.Contains(errs, "no arm takes a strings.Builder") {
		t.Error(errs)
	}
	fieldsRejects(t, `func main() { xs := []int{}; match xs { _ []_ => {}, _ => {} } }`,
		"a type pattern needs an interface value, not a []int")
	fieldsRejects(t, `type H interface { Ping() }
type P struct{}
func (p P) Ping() {}
func f(x int, h H) { match h { _ []_ => {}, _ => {} } }
func g[T H](v T) { var h H = P{}; match h { _ []_ => {}, _ => {} } }
func main() { g(P{}) }`, "this asks what a type parameter or f.value stands for, not what a H holds")
	fieldsRejects(t, `func f[T any](v T) { match v { _ []_ | _ map[_]_ => {}, _ => {} } }
func main() { f(1) }`, "a shape pattern needs an arm of its own")
	fieldsRejects(t, `type E enum { X }
func f[T any](v T) { match v { _ E[_] => {}, _ => {} } }
func main() { f(1) }`, "E needs 0 type arguments, got 1")
}

// What only an unchecked arm names is used, and an unchecked then block
// doesn't make a return missing.
func TestShapePatternUnchecked(t *testing.T) {
	fieldsAccepts(t, `func only(s string) string { return s + "!" }
func kind[T any](v T) string {
	prefix := "a "
	match v {
		_ struct => { return only(prefix) },
		_ => { return "other" }
	}
}
func pick[T any](v T) int {
	if _ struct := v {
		return 1
	} else {
		return 2
	}
}
func main() { fmt.Println(kind(1), pick(1)) }`)
	if _, errs := checkSrc(t, "t.alloy", `package main
import "strings"
func f[T any](v T) { match v { _ struct => { _ = strings.Repeat("a", 1) }, _ => {} } }
func main() { f(1) }`); strings.Contains(errs, "not used") {
		t.Error(errs)
	}
}

// Whether something is unused mustn't depend on which arms a caller's type has
// checked.
func TestShapePatternUses(t *testing.T) {
	// src has one package name, strings, that only the arm uses.
	src := func(body, arg string) string {
		return "package main\nimport (\"fmt\"; \"strings\")\ntype P struct { N int }\ntype G[T any] struct { V T }\n" +
			"func size[T any]() int { return 1 }\n" +
			"func f[T any](v T) { " + body + " }\nfunc main() { fmt.Println(); f(" + arg + ") }\n"
	}
	accepts := func(t *testing.T, src string) {
		if _, errs := checkSrc(t, "t.alloy", src); errs != "" {
			t.Errorf("rejected:\n%s\n---\n%s", src, errs)
		}
	}
	rejects := func(t *testing.T, src, want string) {
		if _, errs := checkSrc(t, "t.alloy", src); !strings.Contains(errs, want) {
			t.Errorf("%s\n--- want %q in:\n%s", src, want, errs)
		}
	}
	arm := func(a string) string { return "match v { _ struct => { " + a + " }, _ => {} }" }
	bodies := map[string]string{
		"var":          arm(`var b strings.Builder; b.WriteString("x")`),
		"slice":        arm(`xs := []strings.Builder{}; fmt.Println(len(xs))`),
		"composite":    arm(`b := strings.Builder{}; fmt.Println(b.String())`),
		"array":        arm(`var a [2]strings.Builder; fmt.Println(len(a))`),
		"map":          arm(`m := map[string]*strings.Builder{}; fmt.Println(len(m))`),
		"conversion":   arm(`var x []strings.Builder; fmt.Println(len(([]strings.Builder)(x)))`),
		"generic arg":  arm(`fmt.Println(size[strings.Builder]())`),
		"type arg":     arm(`var g G[strings.Builder]; fmt.Println(len(g.V.String()))`),
		"func literal": arm(`g := func(b strings.Builder) int { return len(b.String()) }; fmt.Println(g(strings.Builder{}))`),
		"local type":   arm(`type L struct { B strings.Builder }; fmt.Println(len(L{}.B.String()))`),
		"type alias":   arm(`type L = strings.Builder; var b L; fmt.Println(len(b.String()))`),
		"if":           `if _ struct := v { var b strings.Builder; fmt.Println(len(b.String())) }`,
		"for":          `for _ struct := v { var b strings.Builder; fmt.Println(len(b.String())); break }`,
		"if, variable": `n := 1; if _ struct := v { fmt.Println(strings.Repeat("a", n)) }`,
		"written too":  `x := 0; x = 1; ` + arm(`fmt.Println(x, strings.ToUpper("a"))`),
	}
	for name, body := range bodies {
		for _, arg := range []string{"1", "P{1}"} {
			t.Run(name+" "+arg, func(t *testing.T) { accepts(t, src(body, arg)) })
		}
	}
	// Assigning to a variable in an arm doesn't use it, checked or not.
	for _, a := range []string{`x = 1`, `x += 1`, `x++`} {
		for _, arg := range []string{"1", "P{1}"} {
			t.Run(a+" "+arg, func(t *testing.T) {
				rejects(t, src("x := 0; "+arm(a)+"; fmt.Println(strings.ToUpper(\"a\"))", arg), "declared and not used: x")
			})
		}
	}
	for _, a := range []string{`xs = append(xs, 1)`, `b = fmt.Append(b, "x")`} {
		for _, arg := range []string{"1", "P{1}"} {
			t.Run(a+" "+arg, func(t *testing.T) {
				rejects(t, src("xs := []int{}; b := []byte{}; "+arm(a)+"; fmt.Println(strings.ToUpper(\"a\"))", arg), "declared and not used:")
			})
		}
	}
	for _, arg := range []string{"1", "P{1}"} {
		t.Run("closure "+arg, func(t *testing.T) {
			accepts(t, src("x := 0; "+arm(`g := func() { x = 1 }; g()`)+"; fmt.Println(strings.ToUpper(\"a\"))", arg))
		})
	}
}

func TestShapePatternWildcard(t *testing.T) {
	const forms = "_ only stands for a type in a shape pattern: struct, []_, map[_]_, or a generic type with _ for every argument"
	src := func(pat string) string {
		return "type G[T any, U any] struct { V T; W U }\n" +
			"func f[T any](v T) { match v { " + pat + " => {}, _ => {} } }\nfunc main() { f(1) }"
	}
	for _, pat := range []string{"x [][]_", "x []*_", "x map[string]_", "x map[_]int", "x *_", "x [2]_", "x [_]_",
		"x G[_, int]", "x G[G[_]]", "x []G[_]", "x chan _", "x _"} {
		t.Run(pat, func(t *testing.T) { fieldsRejects(t, src(pat), forms) })
	}
	fieldsRejects(t, src("x Shared[_]"), "Shared[_] never matches: a match looks through a shared value")
	fieldsRejects(t, src("x G[_]"), "G needs 2 type arguments, got 1")
}

// A variable used in an unchecked arm by &mut, which the parser reads as a
// type, or assigned there by the closure it is in.
func TestShapePatternUsesMutAndCaptures(t *testing.T) {
	const pre = "type P struct { N int; L []int }\nfunc fill(n mut int) { n = 3 }\nfunc run(g func()) { g() }\n"
	for name, body := range map[string]string{
		"&mut x":           `x := 0; match v { _ struct => { y := &mut x; fill(y) }, _ => {} }`,
		"&mut p.x":         `p := P{}; match v { _ struct => { y := &mut p.N; fill(y) }, _ => {} }`,
		"&mut p.x, deeper": `p := P{}; match v { _ struct => { y := &mut p.L; y.append(1) }, _ => {} }`,
		"closure":          `calls := 0; run(func() { match v { _ struct => { calls += 1 }, _ => {} } })`,
		"closure, if":      `calls := 0; run(func() { if _ struct := v { calls = 1 } })`,
		"closure, ++":      `calls := 0; run(func() { run(func() { match v { _ struct => { calls++ }, _ => {} } }) })`,
		"closure, append":  `xs := []int{}; run(func() { match v { _ struct => { xs = append(xs, 1) }, _ => {} } })`,
	} {
		for _, arg := range []string{"1", "P{}"} {
			t.Run(name+" "+arg, func(t *testing.T) {
				fieldsAccepts(t, pre+"func f[T any](v T) { "+body+" }\nfunc main() { f("+arg+") }")
			})
		}
	}
	// A variable of the closure itself is not a capture.
	for _, arg := range []string{"1", "P{}"} {
		t.Run("local of the closure "+arg, func(t *testing.T) {
			fieldsRejects(t, pre+"func f[T any](v T) { run(func() { n := 0; match v { _ struct => { n = 1 }, _ => {} } }) }\nfunc main() { f("+arg+") }", "declared and not used: n")
		})
	}
}
