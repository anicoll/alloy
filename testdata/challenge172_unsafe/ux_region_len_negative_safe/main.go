// ux_region_len_negative_safe: the second length is negative in round 2:
// the first two rounds are printed, then the ordinary panic.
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
		a := make([]byte, n)
		b := make([]byte, 1<<n-9)
		total = total*7 + len(a) + 3*len(b) + 1000*(tally(a)+tally(b))
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		total += (tally(a) - tally(b)) & 0xfff
		fmt.Println(i, total)
	}
	return total
}

func main() {
	fmt.Println(run([]int{5, 4, 3, 5}))
}
