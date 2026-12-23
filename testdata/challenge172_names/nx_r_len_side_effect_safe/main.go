// nx_r_len_side_effect_safe: each length call counts itself; the total count is printed.
package main

import "fmt"

type counter struct{ calls int }

func (c *counter) next() int {
	c.calls++
	return c.calls%3 + 1
}

func run(c *counter) (t int) {
	for i := range 4 {
		a := make([]byte, c.next())
		b := make([]byte, c.next())
		t = t*5 + tally(a) + tally(b) + len(a)
		fill(a, byte(i+1))
		fill(b, byte(i+2))
	}
	return t
}

func main() {
	c := &counter{}
	fmt.Println(run(c), c.calls)
}

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}
