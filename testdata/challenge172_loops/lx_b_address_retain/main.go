// lx_b_address_retain: a pointer into the previous buffer is compared with the
// new one, and live objects have distinct addresses.
package main

import "fmt"

func main() {
	sizes := []int{8, 8, 8}
	var prev *byte
	same := 0
	for i, n := range sizes {
		b := make([]byte, n)
		b[0] = byte(i + 1)
		if prev == &b[0] {
			same++
		}
		prev = &b[0]
	}
	fmt.Println(same, *prev)
}
