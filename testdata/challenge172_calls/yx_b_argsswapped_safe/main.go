// yx_b_argsswapped_safe: the result is copied before the round ends.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func join(to, from []byte) []byte {
	if len(to) > len(from) {
		return to
	}
	return from
}

func run(sizes []int) int {
	total := 0
	best := []byte{'z'}
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+4*i))
		total += len(join(best, b))
		best = append([]byte(nil), join(b, best)...)
	}
	return total*1000 + int(best[0]) + len(best)
}

func main() { fmt.Println(run([]int{5, 3, 6, 4})) }
