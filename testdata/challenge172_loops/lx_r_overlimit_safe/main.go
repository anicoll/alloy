// lx_r_overlimit_safe: one member of one round is above the default retention
// bound of 1 MiB.
package main

import "fmt"

func main() {
	t := 0
	for i, n := range []int{10, 1<<20 + 5, 10} {
		a := make([]byte, 6)
		b := make([]byte, n)
		t += int(a[5]) + int(b[n-1]) + len(b)
		a[5], b[n-1] = byte(i+1), byte(i+2)
		t += int(a[5]) * int(b[n-1])
	}
	fmt.Println(t)
}
