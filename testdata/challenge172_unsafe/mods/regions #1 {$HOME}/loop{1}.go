package main

import "fmt"

type sink interface{ take(a, b []byte) }

type counter struct{ n int }

func (c *counter) take(a, b []byte) { c.n += int(a[0]) + int(b[0]) }

func run[S sink](s S, sizes []int) int {
	total := 0
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+2)
		fill(a, byte('n'+i))
		fill(b, byte('a'+i))
		s.take(a, b)
		total = total*3 + tally(a) - tally(b)
	}
	return total
}

func main() {
	c := &counter{}
	fmt.Println(run(c, []int{48, 40, 33, 48}), c.n)
}
