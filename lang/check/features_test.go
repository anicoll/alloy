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
