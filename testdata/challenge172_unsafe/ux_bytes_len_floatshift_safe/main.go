// ux_bytes_len_floatshift_safe: 1.0<<s in a length has type int: the
// lengths are 32, 128, 64 and 32.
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
		s := uint(n)
		b := make([]byte, 1.0<<s)
		total = total*7 + len(b) + cap(b) + 1000*tally(b)
		fill(b, byte('a'+i))
		total += tally(b) & 0xfff
	}
	return total
}

func main() {
	fmt.Println(run([]int{5, 7, 6, 5}))
}
