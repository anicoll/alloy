// lx_b_freelist_retain: the buffer is put on a free list that hands all of
// them out after the loop.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

type pool struct{ free [][]byte }

func (p *pool) put(b []byte) { p.free = append(p.free, b) }

func (p *pool) get() []byte {
	b := p.free[len(p.free)-1]
	p.free = p.free[:len(p.free)-1]
	return b
}

func main() {
	sizes := []int{4, 4, 4}
	var p pool
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i*5))
		p.put(b)
	}
	x, y, z := p.get(), p.get(), p.get()
	x[0] = '!'
	fmt.Println(string(x), string(y), string(z))
}
