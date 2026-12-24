package parser

import (
	"strings"
	"testing"
)

func init() {
	for _, s := range []string{
		"type A = map[string]int",
		"type D struct {\n\tAnimal\n\t*Owner\n\tpkg.Thing\n\tList[int]\n\txs []int\n}",
		"type RW interface {\n\tReader\n\tio.Writer\n\tClose()\n}",
		"const n = [...]int{1, 2}",
	} {
		decls = append(decls, struct{ src, want string }{s, ""})
	}
	for _, s := range []string{
		"User{Name: n, Age: 3, ..} := u",
		"(a, (b, _)) := f()",
		"geo.Point{x, y} := p",
		"Pair[int, string]{a, b} := p",
		"if User{Name: \"x\", ..} := u {\n}",
		"if c Circle := s {\n}",
		"if n *Node := s {\n}",
		"if (User{Age: a, ..}, 3) := t {\n}",
		"for c Circle := s.next() {\n}",
		"match s {\n\tc Circle => f(c)\n\t_ pkg.Square => 1\n\txs []int => 2\n\tP{0, y} | P{y, 0} => 3\n\t_ => 0\n}",
		"type P struct {\n\tx int\n}",
		"type P = Q",
		"func fib(n int) int {\n\treturn fib(n - 1)\n}",
		"out:\n{\n\tbreak out\n}",
		"xs.map(func(x) => x * 2)",
		"f(func(a, b) => a < b, 1)",
		"g := func(x int) => x + 1",
		"h := func() => 1",
		"(func(x) => x)(1)",
	} {
		// In the first column these would look like the next declaration.
		bodies = append(bodies, struct{ src, want string }{"\t" + s, s})
	}
}

func TestErrors2(t *testing.T) {
	for _, c := range []struct{ src, want string }{
		{"func f(c <-chan int) {}", "a channel type has no direction"},
		{"func f(c chan<- int) {}", "a channel type has no direction"},
		{"func f() (n int, err error) {}", "results have no names"},
		{"func f() { goto x }", "there is no goto"},
		{"type T struct { x int `json` }", "struct tags are not supported"},
		{"type T interface { int | string }", "an interface can't list types"},
		{"func f() { x := s.(T) }", "there are no type assertions"},
		{"func f() { P{.., x} := p }", "must come last"},
		{"func f() { switch v := x.(type) { } }", "there is no switch on x.(type)"},
		{"import . \"strings\"", "there are no dot imports"},
		{"func f() { x := a[0:1:2] }", "there are no slices with a capacity"},
		{"func f() { x := 2.5i }", "there are no complex numbers"},
	} {
		_, d := parse("package p\n" + c.src)
		if got := errText(d); !strings.Contains(got, c.want) {
			t.Errorf("%q: want %q, got\n%s", c.src, c.want, got)
		}
	}
}
