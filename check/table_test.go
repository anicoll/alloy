package check

import (
	"strings"
	"testing"
)

// rejects holds programs with every message they should give, in order.
// A src without main is the body of main.
var rejects = []struct{ src, want string }{
	{`	x := 5`,
		`declared and not used: x`},
	{`	var x string = 5`,
		`cannot use 5 (a constant integer) as string`},
	{`	x := 1
	x = "a"
	fmt.Println(x)`,
		`cannot use "a" (a constant string) as int`},
	{`	var b byte = 300
	fmt.Println(b)`,
		`constant 300 overflows byte`},
	{`	const c = 10 / 0`,
		`division by zero`},
	{`	xs := []int{1}
	fmt.Println(xs.lenght())`,
		`xs has no field or method lenght (it's a []int)`},
	{`type U struct { Name string }
func main() { u := U{Name: "a"}; fmt.Println(u.name); fmt.Println(U{Nam: "x"}) }`,
		`u has no field or method name (it's a U)
U has no field Nam`},
	{`type U struct { Name string }
func f(u U) string { return u.Name }
func main() { fmt.Println(f(U{Name: "a"})) }`,
		`u.Name only borrows its string here, but the result of the function needs to own it`},
	{`	for i := range 3 { }`,
		`declared and not used: i`},
	{`	x := None`,
		`can't tell the type of None here`},
	{`	s := "a"
	s.append("b")
	n := s + 1`,
		`mismatched types in s + 1: s (type string) and 1 (a constant integer)`},
	{`	fmt.Printf("%d %s\n", "a", 1)
	fmt.Printf("%d\n")
	fmt.Printf("x\n", 1)`,
		`%d needs a number, not a value of type string
%s needs a string, not 1 (type int)
Printf: the format has 1 verb for 0 values
Printf: the format has 0 verbs for 1 value`},
	{`func f() Result[int] { x := g(); return x }
func g() int { return 1 }
func main() { _ = f() }`,
		`cannot use x (type int) as Result[int] in the result of the function`},
	{`	var f float64 = 1
	n := 2
	fmt.Println(f * n)`,
		`mismatched types in f * n: f (type float64) and n (type int)`},
	{`type T struct { t T }
func main() {}`,
		`type T contains itself, so it would be infinitely large`},
	{`	if 1 { }
	x := 3
	if x { }`,
		`if needs a bool, not 1 (a constant integer)
if needs a bool, not x (type int)`},
	{`	break`,
		`break outside a loop`},
	{`	a, b := 1
	c, d := (1, 2, 3)`,
		`2 names on the left, but 1 (a constant integer) is one value
2 names on the left, but this value gives 3`},
	{`func f(xs []int) { xs[0] = 1; xs = []int{} }
func main() { f([]int{1}) }`,
		`can't assign to xs[0]: the parameter only borrows it
can't assign to xs: the parameter only borrows it`},
	{`type P struct { x int }
func (p P) set() { p.x = 1 }
func main() { p := P{1}; p.set() }`,
		`can't assign to p.x: a parameter can't be assigned to`},
	{`	xs := []string{"a"}
	for _, x := range xs { x = x + "b" }`,
		`can't assign to x: it borrows a string and can't hold a new one`},
	{`	x := 1
	x := 2
	fmt.Println(x)`,
		`no new variables on the left of :=`},
	{`func f[T number](x T) T { return x }
func main() { fmt.Println(f("a")) }`,
		`string can't be used here, f needs a type that is number: it is not a number type`},
	{`type W interface { Write(s string) int }
type A struct {}
func (a A) Write(n int) int { return n }
func f(w W) {}
func main() { f(A{}); f(3) }`,
		`A can't be used here, f needs a type that is W: its method Write is func(int) int, the interface asks for func(string) int
int can't be used here, f needs a type that is W: it has no method Write`},
	{`	m := map[string]int{}
	k := "a"
	v := m[k] + 1
	fmt.Println(v)`,
		`mismatched types in m[k] + 1: m[k] (type Option[&int]) and 1 (a constant integer)`},
	{`	total := 0
	xs := parallel([]int{1, 2}, func(x int) int { total += x; return x })
	fmt.Println(xs, total)`,
		`this function changes a variable it captured, but parallel[int, int] calls it from several tasks at once`},
	{`type E enum { A; B(int); C(string) }
func main() { e := E.A; match e { A => {}, B(1) => {} }; match (e, true) { (A, _) => {}, (_, false) => {} } }`,
		`match is not exhaustive: B(any other int) is not handled
match is not exhaustive: (B(_), true) is not handled`},
	{`	x := match 3 { 1 => "a", _ => 2 }
	fmt.Println(x)`,
		`cannot use 2 (a constant integer) as string`},
	{`	xs := []int{1,2}
	ys := xs.map(func(x int) &int { return x })`,
		`map would return []&int, and a list can't hold borrows`},
	{`	f := fmt.Println`,
		`fmt.Println must be called`},
	{`	return 1`,
		`this function returns nothing, but return has a value`},
	{`func f() (int, string) { return 1 }
func main() { a := f(); fmt.Println(a) }`,
		`cannot use 1 (a constant integer) as (int, string)`},
	{`	var e error = "x"
	fmt.Println(strconv.Itoa(1))`,
		`cannot use "x" (a constant string) as error
undefined: strconv`},
	{`	x := 1
	go func() { fmt.Println(x) }`,
		`go needs a function call`},
	{`	s := "abc"
	t := s[0]
	u := s[0:2]
	fmt.Println(t + u)`,
		`mismatched types in t + u: t (type byte) and u (type string)`},
	{`	p := &3
	fmt.Println(p + 1, *p + 1)
	q := nil`,
		`mismatched types in p + 1: p (type *int) and 1 (a constant integer)
undefined: nil`},
	{`type U struct { Name string }
func own_(u own U) {}
func main() { us := []U{}; for _, u := range us { own_(u) }; own_(us[0]) }`,
		`u only borrows its U here, but argument 1 of own_ needs to own it
us[0] only borrows its U here, but argument 1 of own_ needs to own it`},
	{`func (x int) dbl() int { return x * 2 }
func main() { fmt.Println(3, fmt.Foo(1), dbl(3)) }`,
		`undefined: fmt.Foo
undefined: dbl`},
	{`import "os"
func main() { }`,
		`"os" is imported and not used`},
	{`import "nosuch"
func main() { nosuch.F() }`,
		`package "nosuch" not found`},
	{`	outer:
	for { break inner }`,
		`no loop, switch or select around this break is labelled inner`},
	{`	s := []string{"a"}
	t := s
	fmt.Println(len(t))
	var r &string = &s[0]
	r = "x"`,
		`declared and not used: r`},
	{`	rt_print(1)`,
		`undefined: rt_print`},
	{`func f() int { for { break } }
func main() { f() }`,
		`missing return: this function must return int on every path`},
	{`type P struct { r &mut int }
func main() { }`,
		`P can't contain a &mut borrow`},
	{`func f(ch chan int) { select { case x := <-ch: } }
func main() { }`,
		`declared and not used: x`},
	{`	switch 1 { case "a": }`,
		`cannot use "a" (a constant string) as int`},
	{`type I interface { M() }
func main() { var x I; fmt.Println(x) }`,
		`I is an interface and has no zero value, so x needs a value`},
	{`	x := 1
	defer x`,
		`defer needs a function call`},
	{`func f(a int, b string) {}
func main() { f(1); f("a", "b"); f(1, "b", 2) }`,
		`f takes 2 arguments, got 1
cannot use "a" (a constant string) as int
f takes 2 arguments, got 3`},
	{`	for {
		fmt.Println(1)
	}
	x := 1 +
	2.5
	fmt.Println(x % 2)`,
		`operator % doesn't work on x (type float64)`},
	{`func main() { a.b.c = 3; 1 = 2; f()++ }
func f() int { return 1 }`,
		`undefined: a
can't assign to 1: it is not a variable or a part of one
can't assign to f(): it is not a variable or a part of one`},
	{`type U struct { N int }
func (u U) A() {}
func (u U) A() {}
func f() {}
func f() {}
func main() { }`,
		`method A of U is declared twice
f is declared twice in this package`},
	{`	x := 1 << 70
	fmt.Println(x, -1 << 2, uint8(256))`,
		`constant 1180591620717411303424 overflows int
constant 256 overflows byte`},
	{`type Bad struct { s string }
func (b Bad) Error() string { return b.s.clone() }
type M struct { s string }
func (m mut M) Error() string { return m.s.clone() }
type Retry interface { Error() string; Retry() bool }
func f(e error) {}
func g(e mut error) {}
func h(e own error) {}
func (b Bad) Retry() bool { return true }
func main() {
	b := Bad{"b"}
	p := &Bad{"p"}
	f(b)
	f(p)
	g(b)
	h(M{"m"})
	var e error = Bad{"e"}
	if x *Bad := e { fmt.Println(x.s) }
	if Some(x Bad) := Some(move(e)) { fmt.Println(x.s) }
	var r Retry = Bad{"r"}
	h(move(r))
}`,
		`cannot use b (type Bad) as error in argument 1 of f
cannot use p (type *Bad) as error in argument 1 of f
argument 1 of g may replace the value, so it needs a variable of type error, not Bad
M can't be used as an error: its method Error changes the receiver; declare it as func (x M) Error() string
an error never holds a *Bad
a type pattern can't be inside another pattern; bind the part to a name and match on that
Retry can't be used as an error: it has no method clone`},
	{`type A struct { s string }
func (a A) Error() string { return a.s.clone() }
func (a A) clone(n int) A { return A{s: a.s.clone()} }
type B struct { s string }
func (b B) Error() string { return b.s.clone() }
func (b own B) clone() B { return b }
type C struct { s string }
func (c C) Error() string { return c.s.clone() }
func (c C) clone() int { return 1 }
type Shape interface { Area() int; clone() Shape }
func (c C) Area() int { return 1 }
func dup(s Shape) int { return s.clone().Area() }
func main() { xs := []error{A{"a"}, B{"b"}, C{"c"}}; fmt.Println(xs, dup(C{"c"})) }`,
		`A can't be used as an error: its method clone must be declared as func (x A) clone() A
B can't be used as an error: its method clone must be declared as func (x B) clone() B
C can't be used as an error: its method clone must be declared as func (x C) clone() C
C can't be used here, dup needs a type that is Shape: its method clone must be declared as func (x C) clone() C`},
	// What a constant can't hold is refused, not a crash of the compiler.
	{`const a = func() {}`, `a is not constant`},
	{`type T [func() int { return 1 }()]int`, `array length must be a constant`},
	{`const a = go f()
func f() {}
func main() {}`, `a is not constant`},
	{`func f(x [f]int) {}
func main() {}`, `array length must be a constant`},
	{`type T [len(mk())]int
func mk() T { return T{} }
func main() {}`, `array length must be a constant`},
	// A go or defer of a builtin is rewritten to a func literal; these once
	// never settled, and every error of the function was lost.
	{`	m := map[string]int{"a": 1}
	go delete(m, "a")
	var x int = "no"
	fmt.Println(x)`,
		`cannot use "no" (a constant string) as int`},
	{`	m := map[string]int{"a": 1}
	defer delete(m, "a")
	var x int = "no"
	fmt.Println(x)`,
		`cannot use "no" (a constant string) as int`},
}

var accepts = []string{
	`	x := 5
	_ = x`,
	`type U struct { Name string }
func f(u own U) U { return u }
func g(u U) &string { return &u.Name }
func main() { u := U{Name: "a"}; fmt.Println(g(u), f(u).Name) }`,
	`func f(x int) Result[int] { return Ok(x) }
func main() { fmt.Println(f(1).or(2)) }`,
	`type T struct { t *T }
type Tree struct { kids []Tree; up Option[*Tree] }
func main() {}`,
	`func f(xs mut []int) { xs[0] = 1; xs = []int{} }
func main() { a := []int{1}; f(a); fmt.Println(a) }`,
	`	xs := []string{"a"}
	for _, x := range xs { y := x.clone(); y = y + "b"; fmt.Println(y) }`,
	`	m := map[string]int{}
	m["a"]++
	fmt.Println(m["a"].or(0) + 1, m)`,
	`	x, err := 1, 2
	x, z := 3, 4
	fmt.Println(x, err, z)`,
	`type W interface { Write(s string) int }
type A struct {}
func (a A) Write(s string) int { return len(s) }
func f(w W) int { return w.Write("x") }
func main() { fmt.Println(f(A{})) }`,
	`type E enum { A; B(int); C(string) }
func main() { e := E.B(1); match e { A => {}, B(1) => {}, B(n) if n > 3 => {}, B(_) | C(_) => {} } }`,
	`	total := 0
	add := func(n int) { total += n }
	add(1)
	add(2)
	fmt.Println(total)`,
	`	outer:
	for i := range 3 {
		for { if i == 1 { break outer }; continue outer }
	}`,
	`func f() int { for { } }
func g(n int) int { switch { case n > 1: return 1; default: panic("x") } }
func main() { fmt.Println(g(2)); if false { f() } }`,
	`type Shape interface { Area() int; clone() Shape }
type Sq struct { n int }
func (s Sq) Area() int { return s.n }
func dup(s Shape) Shape { return s.clone() }
func main() { var s Shape = Sq{1}; fmt.Println(dup(s).Area(), dup(Sq{2}).Area()) }`,
	`	var a float64 = 1
	b := 2
	fmt.Println(a*float64(b), 1<<3, uint8(255), 7/2, 7/2.0)`,
	`type N struct { kids []N }
const tree = N{kids: []N{N{}}}
func main() { fmt.Println(len(tree.kids)) }`,
}

func program(src string) string {
	if !strings.Contains(src, "func main") {
		src = "func main() {\n" + src + "\n}\n"
	}
	if !strings.HasPrefix(src, "import") {
		src = "import \"fmt\"\n\n" + src + "\nfunc use_() { fmt.Println() }\n"
	}
	return "package main\n\n" + src
}

func TestRejects(t *testing.T) {
	for _, c := range rejects {
		_, errs := checkSrc(t, "t.alloy", program(c.src))
		var got []string
		for _, l := range strings.Split(errs, "\n") {
			if _, msg, ok := strings.Cut(l, ": error: "); ok {
				got = append(got, msg)
			}
		}
		if s := strings.Join(got, "\n"); s != c.want {
			t.Errorf("%s\n--- got:\n%s\n--- want:\n%s", c.src, s, c.want)
		}
	}
}

func TestAccepts(t *testing.T) {
	for _, src := range accepts {
		if _, errs := checkSrc(t, "t.alloy", program(src)); errs != "" {
			t.Errorf("%s\n--- rejected:\n%s", src, errs)
		}
	}
}
