// lx_r_anyarray_retain: an array of two interfaces is copied by value and
// still refers to both buffers.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func main() {
	var pairs [3][2]any
	for i, n := range []int{2, 2, 3} {
		k := make([]byte, n)
		v := make([]byte, n)
		fill(k, byte('k'+3*i))
		fill(v, byte('A'+3*i))
		p := [2]any{k, v}
		pairs[i] = p
	}
	fmt.Printf("%s\n", pairs)
}
