// ux_bytes_len_uint8wrap_safe: k+200 is computed in uint8 and wraps: 100
// gives 44, 40 gives 240, 56 gives 0.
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

type small uint8

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		k := small(n)
		b := make([]byte, k+200)
		total = total*7 + len(b) + cap(b) + 1000*tally(b)
		fill(b, byte('a'+i))
		total += tally(b) & 0xfff
	}
	return total
}

func main() {
	fmt.Println(run([]int{100, 40, 56, 100}))
}
