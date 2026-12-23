// ux_bytes_len_int32shift_safe: int32(1)<<31>>31 is -1, so the third round
// must panic after two rounds are printed.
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
		b := make([]byte, int32(1)<<s>>s)
		total = total*7 + len(b) + cap(b) + 1000*tally(b)
		fill(b, byte('a'+i))
		total += tally(b) & 0xfff
		fmt.Println(i, total)
	}
	return total
}

func main() {
	fmt.Println(run([]int{3, 9, 31, 3}))
}
