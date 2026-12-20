package main

import "fmt"

type A struct{ slots [4][]byte }

func (c *A) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}
func (c *A) Get(i int) string { return string(c.slots[i]) }

func main() {
	var a A
	b := make([]byte, 8, 16)
	copy(b, "abcdefgh")
	a.slots[0] = b
	a.Put(0, []byte("ZZZZZZZZ"))
	fmt.Printf("%q %q\n", a.Get(0), b)
}
