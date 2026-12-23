// lx_b_staletail_safe: lengths shrink and grow, so a stale tail would show up
// in the sum taken before the fill.
package main

import "fmt"

func sum(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func main() {
	sizes := []int{8, 2, 8, 5, 12, 12}
	t := 0
	for _, n := range sizes {
		b := make([]byte, n)
		t = t*2 + sum(b)
		fill(b, 7)
		t += n
	}
	fmt.Println(t)
}
