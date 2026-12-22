// lx_b_uncaughtindex_safe: round 1 indexes one past its own shorter buffer,
// and the uncaught panic names that length.
package main

import "fmt"

func main() {
	sizes := []int{9, 4, 9}
	for i, n := range sizes {
		b := make([]byte, n)
		k := 0
		for k < 5 {
			b[k] = byte(k + i)
			k++
		}
		fmt.Println(len(b), b[4])
	}
}
