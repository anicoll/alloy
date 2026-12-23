package main

import "fmt"

type P struct {
	X int
}

var kept, prev *P

func keep(b *P, c bool) int {
	cur := b
	dst := &cur
	if c {
		dst = &kept
	}
	*dst = cur
	return cur.X
}

func main() {
	for i := range 4 {
		p := &P{X: i}
		keep(p, i >= 0)
		if i > 0 {
			fmt.Println(prev.X)
		}
		prev = kept
	}
}
