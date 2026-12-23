// ux_bytes_len_hugeuint_safe: u-40 wraps to a huge uint in the third round
// and must panic like the ordinary make.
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
		u := uint(n)
		b := make([]byte, u-40)
		total = total*7 + len(b) + cap(b) + 1000*tally(b)
		fill(b, byte('a'+i))
		total += tally(b) & 0xfff
		fmt.Println(i, total)
	}
	return total
}

func main() {
	fmt.Println(run([]int{104, 72, 39, 90}))
}
