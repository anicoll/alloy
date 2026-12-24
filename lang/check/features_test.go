package check

func reject(src, want string) {
	rejects = append(rejects, struct{ src, want string }{src, want})
}

// Local types, aliases and literals with keys.
func init() {
	reject(`type A = B
type B = A
func main() { var a A; _ = a }`, `type A refers to itself
type B refers to itself`)
	reject(`	type T struct { n int }
	type T struct { m int }`, `T is declared twice in this block`)
	reject(`	{ type T struct { n int }; _ = T{1} }
	_ = T{2}`, `undefined type: T`)
	reject(`	x := 1
	type x struct { n int }
	fmt.Println(x)`, `x is already the name of a variable here`)
	reject(`	type T struct { n int; m int }
	fmt.Println(T{1})`, `T has 2 fields, got 1 values`)
	reject(`	var xs [...]int`, `[...]T needs a literal to count`)
	reject(`	fmt.Println([...]int{1: 1, 1: 2})`, `element 1 is given twice`)
	reject(`	i := 2
	fmt.Println([]int{i: 1})`, `the key of a list element is a constant index, not i (type int)`)
	reject(`func init() { }
func main() { }`, `there are no init functions; call what is needed from main`)
	reject(`	a: { break }`, `break outside a loop`)
	reject(`	a: { for { continue a } }`, `continue needs the label of a loop`)
}

const patTypes = `type P struct { X int; Y int }
type U struct { Name string; P P }
type D struct { s string }
func (d mut D) drop() {}
func mk() U { return U{"a", P{1, 2}} }
`

// Struct patterns and destructuring.
func init() {
	reject(patTypes+`func main() { P{X: x} := P{1, 2}; fmt.Println(x) }`,
		`the pattern leaves out field Y; end it with .. to ignore the other fields`)
	reject(patTypes+`func main() { P{X: x, Z: z} := P{1, 2}; fmt.Println(x, z) }`, `P has no field Z`)
	reject(patTypes+`func main() { P{a, b, c} := P{1, 2}; fmt.Println(a, b, c) }`, `P has 2 fields, the pattern has 3`)
	reject(patTypes+`func main() { P{0, b} := P{1, 2}; fmt.Println(b) }`,
		`this pattern may not match; use match, or if pattern := x { .. }`)
	reject(patTypes+`func main() { U{Name: n, ..} := P{1, 2}; fmt.Println(n) }`, `a pattern U{..} can't match a P`)
	reject(patTypes+`func main() { match (P{1, 2}) { P{1, _} => {} } }`, `match is not exhaustive: P{any other int, _} is not handled`)
	reject(patTypes+`func main() { match (D{"x"}) { D{s} => fmt.Println(s) } }`,
		`D has a drop method, so a pattern can't take its fields out`)
	reject(patTypes+`func main() { P{x, x} := P{1, 2}; fmt.Println(x) }`, `x is already declared in this block`)
	reject(patTypes+`func main() { P{x, y} := P{1, 2}; fmt.Println(x) }`, `declared and not used: y`)
	reject(patTypes+`func main() { (a, b, c) := (1, 2); fmt.Println(a, b, c) }`, `3 parts in the pattern, but the tuple has 2`)
}

const ifaceTypes = `type Shape interface { Area() int; mut Grow() }
type Named interface { Name() string; mut Grow() }
type C struct { L []int }
func (c C) Area() int { return len(c.L) }
func (c mut C) Grow() { c.L = append(c.L, 1) }
func (c C) Name() string { return "c" }
type Z struct {}
func mk() Shape { return C{[]int{1}} }
`

// Type patterns and conversions between interfaces.
func init() {
	reject(ifaceTypes+`func main() { s := mk(); match s { c C => fmt.Println(c.L) } }`,
		`match is not exhaustive: a Shape can hold a value of another type`)
	reject(ifaceTypes+`func main() { s := mk(); match s { c C if len(c.L) > 1 => {}, n Named if n.Name() == "" => {} } }`,
		`match is not exhaustive: a Shape can hold a value of another type`)
	reject(ifaceTypes+`func main() { s := mk(); match s { Z => {}, _ => {} } }`, `a Shape never holds a Z: it has no method Area`)
	reject(ifaceTypes+`func main() { x := 3; match x { c C => fmt.Println(c.L), _ => {} } }`, `a type pattern needs an interface value, not a int`)
	reject(ifaceTypes+`func main() { s := Some(mk()); match s { Some(c C) => fmt.Println(c.L), _ => {} } }`,
		`a type pattern can't be inside another pattern; bind the part to a name and match on that`)
	reject(ifaceTypes+`func main() { s := mk(); match s { C | Named => {}, _ => {} } }`,
		`an interface can't be an alternative; give it an arm of its own`)
	reject(ifaceTypes+`func rep(n mut Named) { n = C{[]int{}} }
func main() { s := mk(); if n Named := s { rep(n) } }`,
		`can't change n: it is a view of another interface value, which only its own methods can change`)
	reject(ifaceTypes+`func main() { s := mk(); if n Named := s { n = C{[]int{}} } }`,
		`can't assign to n: it is a view of another interface value, which only its own methods can change`)
	reject(ifaceTypes+`func main() { s := mk(); var n Named = s; fmt.Println(n.Name()) }`,
		`Shape can't be used as Named: it has no method Name`)
	reject(ifaceTypes+`func main() { s := mk(); if c C := s { t := c.L; fmt.Println(t) }; if c C := s { var l []int = c.L; fmt.Println(l) } }`,
		`c.L only borrows its []int here, but variable l needs to own it`)
}

const embedTypes = `type A struct { N int; S string }
type B struct { N int; T string }
func (a A) Hello() int { return 1 }
func (b B) Hello() int { return 2 }
func (a own A) Eat() string { return "" }
type AB struct { A; B }
type Deep struct { AB }
func mk() AB { return AB{A{1, "s"}, B{2, "t"}} }
type Hi interface { Hello() int }
`

// Embedding.
func init() {
	reject(embedTypes+`func main() { x := mk(); fmt.Println(x.N) }`, `N is ambiguous: it is in A and in B`)
	reject(embedTypes+`func main() { x := mk(); fmt.Println(x.Hello()) }`, `Hello is ambiguous: it is in A and in B`)
	reject(embedTypes+`func main() { x := Deep{mk()}; fmt.Println(x.S, x.Hello()) }`, `Hello is ambiguous: it is in AB.A and in AB.B`)
	reject(embedTypes+`func f(h Hi) {}
func main() { f(mk()) }`, `AB can't be used here, f needs a type that is Hi: Hello is ambiguous: it is in A and in B`)
	reject(embedTypes+`func f(x AB) { x.S = "a" }
func main() { f(mk()) }`, `can't assign to x.S: the parameter only borrows it`)
	reject(embedTypes+`func main() { x := AB{S: "a"}; _ = x }`, `AB has no field S`)
	reject(embedTypes+`type C struct { A; A }
func main() { }`, `A is declared twice in C`)
	reject(embedTypes+`type C struct { A int; A }
func main() { }`, `A is declared twice in C`)
	reject(`type A struct { A }
func main() { }`, `type A contains itself, so it would be infinitely large`)
	reject(`type I interface { J }
type J interface { I }
func main() { }`, `interface I embeds itself`)
	reject(`type I interface { int }
func main() { }`, `an interface can only embed interfaces, not int`)
	reject(`type I interface { comparable; F() }
func main() { var x []I; _ = x }`, `I holds the constraint comparable, so it can only be a constraint, not the type of a value`)
	reject(`type I interface { F() }
type J interface { I; F() int }
func main() { }`, `method F is asked for twice, as func() int and as func()`)
}

const inferTypes = `func ap[T, U any](xs []T, f func(T) U) []U { var out []U; for _, x := range xs { out = append(out, f(x)) }; return out }
func pick[T any](f func(T)) { }
func two(f func(int, int) int) { }
`

// Func literals without types.
func init() {
	reject(`	f := func(x) => x; fmt.Println(f(1))`, `the type of x isn't known here`)
	reject(`	f := func(x) { }; f(1)`, `the type of x isn't known here`)
	reject(inferTypes+`func main() { pick(func(x) { }) }`, `the type of x isn't known here`)
	reject(inferTypes+`func main() { two(func(x) => x) }`, `this func takes 1 argument, but one with 2 is needed here`)
	reject(inferTypes+`func main() { fmt.Println(ap(1, func(x) => x)) }`, `the type of x isn't known here`)
	reject(inferTypes+`func main() { fmt.Println(ap([]string{"a"}, func(x) => x)) }`,
		`x only borrows its string here, but the result of the function needs to own it`)
	reject(inferTypes+`func main() { fmt.Println(ap([]int{1}, func(x) { if x == 1 { return 1 }; return "a" })) }`,
		`cannot use "a" (a constant string) as int`)
	reject(inferTypes+`func main() { fmt.Println(ap([]int{1}, func(x) { if x == 1 { return 1 } })) }`,
		`missing return: this function must return int on every path`)
	reject(inferTypes+`func main() { fmt.Println(ap([]int{1}, func(x) => Some(x)? + 1)) }`,
		`the result type of this func isn't known, so ? can't be used`)
	reject(`	var f func(int) = func(x) => x + 1; f(1)`, `x + 1 is worked out but not used`)
	reject(`	var f func(int) int = func(x) => "a"; f(1)`, `cannot use "a" (a constant string) as int`)
}

// Functions inside functions.
func init() {
	reject(`	func f(n int) { f(n) }`, `declared and not used: f`)
	reject(`	func f(n int) { }
	f = f`, `can't assign to f: it is not a variable`)
	reject(`	func f(n int) { }
	f(1, 2)`, `f takes 1 argument, got 2`)
	reject(`	func f() { }
	func f() { }
	f()`, `f is already declared in this block`)
	reject(`	ys := []int{1}
	func f() []int { return move(ys) }
	fmt.Println(f())`, `ys was captured by this closure, which only borrows it; it can't be moved out move`)
	reject(`func g(p int) { func f() { p = 1 }; f() }
func main() { g(1) }`, `can't assign to p: a parameter can't be assigned to`)
	reject(`	n := 0
	func inc() { n++ }
	cb := inc
	t := go cb()
	t.wait()`, `cb changes a variable it captured, so a task can't use it`)
}

// Constants that are data.
func init() {
	reject(`type D struct { s string }
func (d mut D) drop() {}
const a = D{"x"}
func main() { _ = a }`, `a is not constant`)
	reject(`func f() int { return 1 }
const a = [2]int{f(), 1}
func main() { _ = a }`, `a is not constant`)
	reject(`const a = []int{1}
func main() { a[0] = 2 }`, `can't assign to a[0]: it is a constant`)
	reject(`const a = []int{1}
func main() { a.append(2) }`, `can't call a.append: it changes a, but it is a constant`)
	reject(`const a = []int{1}
func main() { b := move(a); fmt.Println(b) }`, `a only borrows its []int here, but move needs to own it`)
}

// Things Go has.
func init() {
	reject(`	f := func(n int) int { return f(n) }
	fmt.Println(f(1))`, `undefined: f`)
	reject(`	xs := []int{1}
	clear(xs)`, `clear only works on maps`)
	reject(`	recover()`, `undefined: recover`)
}
