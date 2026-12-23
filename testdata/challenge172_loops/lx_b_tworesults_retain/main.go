// lx_b_tworesults_retain: the second result of the callee aliases the buffer
// of the first round.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func split(b []byte) (head, tail []byte) {
	m := len(b) / 2
	return b[:m], b[m:]
}

func main() {
	sizes := []int{8, 6, 8}
	var keep []byte
	n0 := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+6*i))
		h, t := split(b)
		n0 += len(h)
		if i == 0 {
			keep = t
		}
	}
	fmt.Println(n0, string(keep))
}
