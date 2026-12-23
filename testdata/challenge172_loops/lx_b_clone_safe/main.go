// lx_b_clone_safe: only a clone of the buffer is kept.
package main

import (
	"bytes"
	"fmt"
)

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func main() {
	sizes := []int{4, 4, 4}
	var kept [][]byte
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+3*i))
		kept = append(kept, bytes.Clone(b[1:]))
	}
	fmt.Printf("%s\n", kept)
}
