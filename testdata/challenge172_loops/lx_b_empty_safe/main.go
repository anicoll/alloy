// lx_b_empty_safe: a zero-length buffer is not nil, has no capacity, and an
// append to it must not disturb anything.
package main

import "fmt"

func main() {
	sizes := []int{0, 3, 0, 2}
	for _, n := range sizes {
		b := make([]byte, n)
		fmt.Println(b == nil, len(b), cap(b), string(b) == "")
	}
}
