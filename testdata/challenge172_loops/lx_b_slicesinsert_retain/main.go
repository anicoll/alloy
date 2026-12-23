// lx_b_slicesinsert_retain: slices.Insert stores the header at the front of a
// slice of slices.
package main

import (
	"fmt"
	"slices"
)

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func main() {
	sizes := []int{3, 5, 4}
	var rows [][]byte
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+6*i))
		rows = slices.Insert(rows, 0, b)
	}
	fmt.Printf("%s\n", rows)
}
