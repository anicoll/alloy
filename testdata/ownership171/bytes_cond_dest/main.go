// The callees store the buffer through a pointer to a local variable or to
// something else, and the other thing outlives the call.
package main

import "fmt"

var kept, prev []byte

type cache struct{ last []byte }

func keep(b []byte, c bool) int {
	cur := b
	dst := &cur
	if c {
		dst = &kept
	}
	*dst = cur
	return len(cur)
}

func (c *cache) put(b []byte) int {
	cur := b
	dst := &cur
	for range 2 {
		*dst = cur
		dst = &c.last
	}
	return len(cur)
}

// out has two callers' variables or its own as destination.
func out(o *[]byte, b []byte) int {
	cur := b
	dst := &cur
	if o != nil {
		dst = o
	}
	*dst = cur
	return len(cur)
}

func main() {
	n := 3
	for i := range 4 {
		b := make([]byte, n)
		b[0] = byte('a' + i)
		keep(b, i >= 0)
		if i > 0 {
			fmt.Print(string(prev[:1]), " ")
		}
		prev = kept
	}
	c := &cache{}
	for i := range 4 {
		b := make([]byte, n)
		b[0] = byte('e' + i)
		if i > 0 {
			fmt.Print(string(c.last[:1]), " ")
		}
		c.put(b)
	}
	var o []byte
	for i := range 4 {
		b := make([]byte, n)
		b[0] = byte('i' + i)
		if i > 0 {
			fmt.Print(string(o[:1]), " ")
		}
		out(nil, b)
		out(&o, b)
	}
	fmt.Println()
}
