// ux_bytes_len_floatconst_safe: 1e5 is an untyped float constant with an
// integral value, so it is a valid length.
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

const size = 1e5

func run(sizes []int) int {
	total := 0
	for i := range sizes {
		b := make([]byte, size)
		total = total*7 + len(b) + cap(b) + 1000*tally(b)
		fill(b, byte('a'+i))
		total += tally(b) & 0xfff
	}
	return total
}

func main() {
	fmt.Println(run([]int{1, 2, 3}))
}
