// lx_b_samelineboth_safe: two buffers made on one line are live together and
// both die with the round.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func main() {
	sizes := []int{4, 3, 6}
	for i, n := range sizes {
		a, b := make([]byte, n), make([]byte, n+1)
		fill(a, byte('a'+i))
		fill(b, byte('m'+i))
		copy(a[1:], b)
		fmt.Println(string(a), string(b))
	}
}
