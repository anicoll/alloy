// lx_g_overlimit_safe: one round grows past the default retention bound of 1
// MiB.
package main

import "fmt"

func main() {
	reps := []int{3, 1 << 18, 5, 1}
	t := 0
	for i, n := range reps {
		var buf []byte
		for range n {
			buf = append(buf, byte(i), 1, 2, 3, 4)
		}
		t += len(buf) + int(buf[0]) + int(buf[len(buf)-1])
	}
	fmt.Println(t)
}
