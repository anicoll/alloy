// lx_b_slotarray_retain: a local array keeps the last three buffers while
// newer ones are filled.
package main

import "fmt"

func sum(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

func main() {
	sizes := []int{4, 4, 4, 4, 4}
	var ring [3][]byte
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		b[0] = byte(i + 1)
		ring[i%3] = b
		for _, r := range ring {
			total = total*2 + sum(r)
		}
	}
	fmt.Println(total)
}
