// calls_dup_safe: one buffer in two argument positions, both read only.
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

func blend(dst, src []byte) int {
	return len(dst) + tally(src)
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		total += blend(b, b)
	}
	return total
}

func main() {
	fmt.Println(run([]int{40, 33, 48, 40}))
}
