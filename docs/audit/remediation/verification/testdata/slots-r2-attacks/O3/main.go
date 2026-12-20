package main

import "fmt"

type A struct{ slots [4][]byte }

func (c *A) Put(i int, in []byte, n int) {
	d := make([]byte, n)
	copy(d, in)
	c.slots[i] = d
}
func (c *A) Get(i int) string { return string(c.slots[i]) }

func main() {
	var a A
	a.Put(0, []byte("abcdefgh"), 8)
	a.Put(0, nil, 8)
	fmt.Printf("%q\n", a.Get(0))
	a.Put(0, []byte("abcdefgh"), 8)
	a.Put(0, []byte("xy"), 8)
	fmt.Printf("%q\n", a.Get(0))
	a.Put(0, []byte("abcdefgh"), 8)
	var q []byte
	a.Put(0, q, 3)
	fmt.Printf("%q\n", a.Get(0))
}
