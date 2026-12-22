// ux_region_len_shifts_safe: both shifted constants take type int: 1.0<<s
// is 8, 2, 16, 8 and 'a'<<k>>k is always 97.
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
		s, k := uint(n), uint(n*10)
		a := make([]byte, 1.0<<s)
		b := make([]byte, 'a'<<k>>k)
		total = total*7 + len(a) + 3*len(b) + 1000*(tally(a)+tally(b))
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		total += (tally(a) - tally(b)) & 0xfff
	}
	return total
}

func main() {
	fmt.Println(run([]int{3, 1, 4, 3}))
}
