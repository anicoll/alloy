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
