// What the fields of a record hold outlives the iteration; the record does not.
// Every loop may reuse the record, and must give each iteration new fields.
package main

import "fmt"

type child struct{ name string }

type base struct {
	c  *child
	xs []int
}

type rec struct {
	base
	n    int
	tags []string
	a    [2]*child
	v    any
	f    func() int
}

var (
	children []*child
	slices   [][]int
	tagged   [][]string
	arrays   [][2]*child
	values   []any
	funcs    []func() int
)

func keep(c *child) { children = append(children, c) }

func main() {
	// A pointer, a slice, an interface and a function that the record held.
	for i := range 3 {
		r := &rec{n: i, v: fmt.Sprint("v", i), f: func() int { return i }}
		r.c = &child{name: fmt.Sprint("c", i)}
		r.xs = []int{i, i + 1}
		c := r.c
		keep(c)
		slices = append(slices, r.xs)
		values = append(values, r.v)
		funcs = append(funcs, r.f)
	}
	// A slice that grows in the record.
	for i := range 3 {
		r := &rec{n: i}
		for j := range i + 1 {
			r.tags = append(r.tags, fmt.Sprint(i, j))
		}
		tagged = append(tagged, r.tags)
	}
	// An array is copied out of the record.
	for i := range 3 {
		r := new(rec)
		r.a[1] = &child{name: fmt.Sprint("a", i)}
		arrays = append(arrays, r.a)
	}
	// The elements of a slice of references.
	for i := range 3 {
		cs := make([]*child, i+1)
		cs[i] = &child{name: fmt.Sprint("s", i)}
		children = append(children, cs[i])
	}
	for _, c := range children {
		fmt.Print(c.name, " ")
	}
	for _, a := range arrays {
		fmt.Print(a[0] == nil, a[1].name, " ")
	}
	for _, f := range funcs {
		fmt.Print(f(), " ")
	}
	fmt.Println(slices, tagged, values)
}
