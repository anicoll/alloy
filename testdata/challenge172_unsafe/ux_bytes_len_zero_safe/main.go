// ux_bytes_len_zero_safe: lengths of zero before and after a long buffer:
// empty, not nil, capacity zero.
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

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, max(n-9.0, 0))
		total = total*7 + len(b) + cap(b) + 1000*tally(b)
		if b == nil {
			total++
		}
		fill(b, byte('a'+i))
		total += tally(b) & 0xfff
	}
	return total
}

func main() {
	fmt.Println(run([]int{9, 73, 1, 40, 9}))
}
