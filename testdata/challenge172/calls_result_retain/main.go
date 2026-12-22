// calls_result_retain: a callee returns its argument; the result is carried
// to the end of the loop.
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
	var best []byte
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		best = choose(best, b, len(best) > 0)
	}
	return total + tally(best)
}

func main() {
	fmt.Println(run([]int{40, 33, 48, 40}))
}
