// calls_dupnested_safe: a callee passes its one parameter on in two positions.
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
}
