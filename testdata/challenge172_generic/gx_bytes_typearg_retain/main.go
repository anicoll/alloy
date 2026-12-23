// gx_bytes_typearg_retain: the keeping instance is named only inside another generic function.
package main

import "fmt"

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

type sink interface{ take(b []byte) }

type count struct{ total int }

func (c *count) take(b []byte) { c.total = c.total*3 + tally(b) }

type chain[K any] struct {
	key  K
	data []byte
	next *chain[K]
}

func (c *chain[K]) take(b []byte) { c.next = &chain[K]{key: c.key, data: b, next: c.next} }

func feed[S sink](s S, sizes []int) {
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		s.take(b)
	}
}

func relay[K any](k K, sizes []int) {
	c := &chain[K]{key: k}
	feed(c, sizes)
	for n := c.next; n != nil; n = n.next {
		fmt.Println(n.key, string(n.data))
	}
}

func main() {
	sizes := []int{6, 4, 5}
	c := &count{}
	feed(c, sizes)
	fmt.Println(c.total)
	relay(7, sizes)
}
