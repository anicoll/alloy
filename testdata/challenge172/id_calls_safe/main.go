// id_calls_safe: one callee called twice per round, never asked to keep.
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

var kept []byte

func maybe(b []byte, keep bool) int {
	if keep {
		kept = b
	}
	return tally(b)
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		total += maybe(b, false) + maybe(b, false)
	}
	return total
}

func main() {
	fmt.Println(run([]int{40, 33, 48, 40}))
}
