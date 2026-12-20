package main

import "fmt"

type A struct{ slots [4][]byte }

// copy with dest variable that is not the new slice: copy(other, d) and copy(d, d)
func (c *A) Put(i int, in []byte) {
	d := make([]byte, len(in))
	other := in
	copy(d, other)
	copy(d, d)
	copy(other, d)
	c.slots[i] = d
}
func (c *A) Get(i int) string { return string(c.slots[i]) }

func main() {
	var a A
	b := []byte("abcdef")
	a.Put(0, b)
	a.Put(0, []byte("ghijkl"))
	fmt.Printf("%q %q\n", a.Get(0), b)
}
