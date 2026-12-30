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
