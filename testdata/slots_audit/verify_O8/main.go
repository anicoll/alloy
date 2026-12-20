package main

import "fmt"

type A struct{ slots [4][]byte }

func (c *A) Put(i int, in []byte, n int) {
	d := make([]byte, n)
	copy(d, in)
	c.slots[i] = d
}
func (c *A) Get(i int) string { return string(c.slots[i]) }

type B struct{ a A }

func main() {
	var a A
	b := make([]byte, 8, 16)
	copy(b, "abcdefgh")
	a.slots[0] = b
	a.Put(0, b, 10)
	fmt.Printf("%q %q\n", a.Get(0), b)
}
