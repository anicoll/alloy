package main

import "fmt"

type sink interface{ take(b []byte) }

type counter struct{ n int }

func (c *counter) take(b []byte) { c.n += int(b[0]) }

func run[S sink](s S, sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		s.take(b)
		total = total*3 + tally(b)
	}
	return total
}

func main() {
	c := &counter{}
	fmt.Println(run(c, []int{48, 40, 33, 48}), c.n)
}
