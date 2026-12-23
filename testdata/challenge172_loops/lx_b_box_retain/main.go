// lx_b_box_retain: the buffer is boxed as any and recovered by a type
// assertion after the loop.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func main() {
	sizes := []int{3, 3, 3}
	var log []any
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('k'+2*i))
		log = append(log, i, b)
	}
	for _, v := range log {
		if b, ok := v.([]byte); ok {
			fmt.Println(string(b))
		}
	}
}
