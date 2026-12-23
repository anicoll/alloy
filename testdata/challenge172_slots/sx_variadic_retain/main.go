// sx_variadic_retain: the variadic call passes a slice of the array, and the
// callee returns one of its elements.
package main

import "fmt"

type poll struct {
	ans [3][]byte
}

func (p *poll) Vote(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	p.ans[i] = d
}

func longest(bs ...[]byte) []byte {
	var best []byte
	for _, b := range bs {
		if len(b) > len(best) {
			best = b
		}
	}
	return best
}

func main() {
	p := &poll{}
	for i, s := range []string{"no", "maybe", "yes"} {
		p.Vote(i, []byte(s))
	}
	win := longest(p.ans[:]...)
	p.Vote(1, []byte("never"))
	fmt.Println(string(win), string(p.ans[1]))
}
