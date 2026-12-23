// lx_g_calleesum_safe: a callee reads the grown buffer, and a continue skips
// some rounds.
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
	limits := []int{50, 3, 0, 12, 40}
	t := 0
	for i, n := range limits {
		var buf []byte
		for j := 0; j < n; j++ {
			buf = append(buf, byte(i+j))
		}
		if len(buf) == 0 {
			continue
		}
		t = t*7 + sum(buf)
	}
	fmt.Println(t)
}
