package main

import (
	"fmt"

	"example.com/nx/nx_r_two_mains/lib"
)

type keeper struct{ all []string }

type pair struct{ a, b []byte }

func (p *pair) Pair(a, b []byte) {
	if p.a == nil {
		p.a, p.b = a, b
	}
}

func main() {
	p := &pair{}
	lib.Each([]int{3, 3, 2}, p)
	fmt.Println(string(p.a), string(p.b))
}
