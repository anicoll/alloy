package main

import "fmt"

type child struct{ parent *rec }
type rec struct {
	n int
	c *child
}

var kept []*child

func link(r *rec) { r.c.parent = r }

func main() {
	for i := range 3 {
		c := &child{}
		r := &rec{n: i, c: c}
		link(r)
		kept = append(kept, c)
	}
	for _, c := range kept {
		fmt.Print(c.parent.n, " ")
	}
	fmt.Println()
}
