// calls_result_safe: a callee returns its argument; the result dies in the iteration.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

func choose(a, b []byte, first bool) []byte {
	if first {
		return a
	}
	return b
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		x := choose(b, b, i == 0)
		total += tally(x)
	}
	return total
}

func main() {
	fmt.Println(run([]int{40, 33, 48, 40}))
}
