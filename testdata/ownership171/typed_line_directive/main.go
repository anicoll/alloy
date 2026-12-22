// As bytes_line_directive, with records.
package main

import "fmt"

type rec struct {
	n    int
	data [8]int
}

type copies struct{ out []int }

type keeps struct{ out []*rec }

func (c *copies) Run(n int) {
	for i := range n {
//line x.go:10:1
		r := &rec{n: i}
//line main.go:20
		c.out = append(c.out, r.n)
	}
}

func (k *keeps) Run(n int) {
	for i := range n {
//line x.go:10:1
		r := &rec{n: i}
//line main.go:29
		k.out = append(k.out, r)
	}
}

func main() {
	c, k := &copies{}, &keeps{}
	c.Run(3)
	var r interface{ Run(int) } = k
	r.Run(3)
	fmt.Println(c.out, k.out[0].n, k.out[1].n, k.out[2].n)
}
