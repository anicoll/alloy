package main

import "fmt"

type A struct{ slots [4][]byte }

func (c *A) Put(i int, in []byte) {
	n := len(in)
	d := make([]byte, n)
	copy(d, in)
	c.slots[i] = d
}
func (c *A) Get(i int) string { return string(c.slots[i]) }
func (c *A) Shift(i int)      { c.Put(i, c.slots[i][2:]) }
func (c *A) Trunc(i int)      { c.Put(i, c.slots[i][:0]) }

func main() {
	var a A
	a.Put(0, []byte("abcdefgh"))
	a.Shift(0)
	fmt.Printf("%q\n", a.Get(0))
	a.Trunc(0)
	fmt.Printf("%q\n", a.Get(0))
}
