// gx_bytes_sameshape_retain: two pointer type arguments share one compiled body but not one behaviour.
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

type hold struct{ all [][]byte }

func (h *hold) take(b []byte) { h.all = append(h.all, b) }

func feed[S sink](s S, sizes []int) {
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		s.take(b)
	}
}

func main() {
	sizes := []int{6, 4, 5}
	c := &count{}
	feed(c, sizes)
	fmt.Println(c.total)
	h := &hold{}
	fs := []func(*hold, []int){feed[*hold]}
	fs[0](h, sizes)
	for _, b := range h.all {
		fmt.Println(string(b))
	}
}
