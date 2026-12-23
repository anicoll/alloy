// lx_b_samebasename_retain: two packages named util differ only in that the
// second keeps the buffer.
package main

import (
	"fmt"

	"example.com/challenge172loops/lx_b_samebasename_retain/one"
	"example.com/challenge172loops/lx_b_samebasename_retain/two"
)

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func main() {
	sizes := []int{5, 4, 5}
	t := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i*6))
		t += one.Use(b)
		t += two.Use(b)
	}
	fmt.Println(t, two.Dump())
}
