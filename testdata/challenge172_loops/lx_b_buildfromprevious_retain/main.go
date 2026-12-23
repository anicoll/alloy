// lx_b_buildfromprevious_retain: each new buffer is filled from the previous
// one after it has been made.
package main

import "fmt"

func main() {
	sizes := []int{3, 3, 3, 3}
	cur := []byte("abc")
	for _, n := range sizes {
		b := make([]byte, n)
		for j := range b {
			b[j] = cur[(j+1)%len(cur)] + 1
		}
		cur = b
	}
	fmt.Println(string(cur))
}
