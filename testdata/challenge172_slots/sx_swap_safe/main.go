// sx_swap_safe: after the swap each value is still held by exactly one slot.
package main

import "fmt"

type bufs struct {
	ab [2][]byte
}

func (b *bufs) Fill(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	b.ab[i] = d
}

func (b *bufs) Flip() { b.ab[0], b.ab[1] = b.ab[1], b.ab[0] }

func main() {
	b := &bufs{}
	b.Fill(0, []byte("front"))
	b.Fill(1, []byte("back!"))
	b.Flip()
	b.Fill(0, []byte("fresh"))
	fmt.Println(string(b.ab[0]), string(b.ab[1]))
}
