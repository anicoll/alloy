// lx_t_embeddedpointer_safe: the embedded pointer refers to a record made
// outside, and that is what is kept.
package main

import "fmt"

type base struct{ id int }

func (b *base) ref() *base { return b }

type slot struct {
	*base
	label string
}

func main() {
	bases := []*base{{1}, {2}, {3}, {4}}
	var kept []*base
	for i := range 3 {
		ss := make([]slot, i+2)
		for j := range ss {
			if ss[j].base == nil {
				ss[j].base = bases[(i+j)%4]
			}
		}
		kept = append(kept, ss[1].ref())
	}
	for _, b := range kept {
		fmt.Print(b.id, " ")
	}
	fmt.Println()
}
