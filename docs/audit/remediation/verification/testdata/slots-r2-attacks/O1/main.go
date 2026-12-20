package main

import "fmt"

type A struct{ slots [4][]byte }

func (c *A) Put(i int, in []byte) {
	d := make([]byte, len(in)+2)
	copy(d, in)
	c.slots[i] = d
}
func (c *A) Get(i int) string { return string(c.slots[i]) }
func (c *A) Self(i int)       { c.Put(i, c.slots[i]) }

func main() {
	var a A
	a.Put(0, []byte("abcdefgh"))
	a.Self(0)
	fmt.Printf("%q\n", a.Get(0))
}
