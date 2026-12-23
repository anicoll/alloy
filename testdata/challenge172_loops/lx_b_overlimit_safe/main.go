// lx_b_overlimit_safe: the middle length is above the default retention bound
// of 1 MiB.
package main

import "fmt"

func main() {
	sizes := []int{100, 1<<20 + 1, 100, 1 << 20}
	t := 0
	for i, n := range sizes {
		b := make([]byte, n)
		t += int(b[0]) + int(b[n-1]) + len(b)
		b[0], b[n-1] = byte(i+1), byte(i+1)
	}
	fmt.Println(t)
}
