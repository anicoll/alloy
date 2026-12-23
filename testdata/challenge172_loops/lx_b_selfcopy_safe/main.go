// lx_b_selfcopy_safe: copy between overlapping parts of one buffer behaves as
// if through a temporary.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func main() {
	sizes := []int{6, 5, 7}
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		copy(b[1:], b)
		copy(b[:2], b[3:])
		fmt.Println(string(b))
	}
}
