// yx_b_firstcall_safe: both calls go to the same callee and the one that keeps something keeps a copy.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

var kept []byte

func look(b []byte, keep bool) int {
	if keep {
		kept = append([]byte(nil), b...)
	}
	return len(b) + int(b[0])
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+4*i))
		total += look(b, i == 1)
		total += look(b, false)
	}
	return total
}

func main() {
	fmt.Println(run([]int{5, 6, 3, 4}))
	fmt.Println(string(kept))
}
