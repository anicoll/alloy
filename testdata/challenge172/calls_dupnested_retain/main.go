// calls_dupnested_retain: a callee passes its one parameter on in two
// positions; only the second is kept.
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

func second(dst, src []byte) int {
	if kept == nil {
		kept = src
	}
	return len(dst) + tally(src)
}

func both(p []byte) int { return second(p, p) + 1 }

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		total += both(b)
	}
	return total
}

func main() {
	fmt.Println(run([]int{40, 33, 48, 40}))
	fmt.Println(string(kept))
}
