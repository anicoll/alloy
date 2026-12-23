// ux_bytes_len_convshift_safe: in uint8(1<<s) the constant has type uint8,
// so s = 8 gives 0 and s = 7 gives 128.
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
		b := make([]byte, int(uint8(1<<s))+3)
		total = total*7 + len(b) + cap(b) + 1000*tally(b)
		fill(b, byte('a'+i))
		total += tally(b) & 0xfff
	}
	return total
}

func main() {
	fmt.Println(run([]int{7, 8, 3, 7}))
}
