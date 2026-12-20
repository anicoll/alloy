package main

import "fmt"

type A struct{ slots [4][]byte }

func (c *A) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	copy(d[1:], d)
	c.slots[i] = d
}
func (c *A) Put2(i int, in []byte) {
	d := make([]byte, len(in))
	e := d[1:]
	copy(e, in)
	copy(d, in)
	c.slots[i] = d
}
func (c *A) Get(i int) string { return string(c.slots[i]) }

func main() {
	var a A
	a.Put(0, []byte("abcdef"))
	a.Put(0, []byte("ghijkl"))
	fmt.Printf("%q\n", a.Get(0))
	a.Put2(0, []byte("mnopqr"))
	fmt.Printf("%q\n", a.Get(0))
}
