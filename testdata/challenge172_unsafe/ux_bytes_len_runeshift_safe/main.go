// ux_bytes_len_runeshift_safe: in 'a'<<s>>s the rune constant takes type
// int, as it would in make([]byte, 'a'); the length is 97 for every s.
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
		b := make([]byte, 'a'<<s>>s)
		total = total*7 + len(b) + cap(b) + 1000*tally(b)
		fill(b, byte('a'+i))
		total += tally(b) & 0xfff
	}
	return total
}

func main() {
	fmt.Println(run([]int{0, 30, 40, 25}))
}
