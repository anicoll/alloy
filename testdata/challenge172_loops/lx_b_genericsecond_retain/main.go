// lx_b_genericsecond_retain: the generic helper returns its second argument,
// and both arguments are the same buffer.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func second[A, B any](_ A, b B) B { return b }

func main() {
	sizes := []int{4, 6, 4}
	var keep []byte
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('d'+3*i))
		k := second(b, b)
		if i == 1 {
			keep = k
		}
	}
	fmt.Println(string(keep))
}
