// ux_region_len_wrap_safe: uint8 lengths wrap: k+250 gives 4, 250, 14, 4;
// k*3 gives 30, 0, 60, 30.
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
		k := uint8(n)
		a := make([]byte, k+250)
		b := make([]byte, k*3)
		total = total*7 + len(a) + 3*len(b) + 1000*(tally(a)+tally(b))
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		total += (tally(a) - tally(b)) & 0xfff
	}
	return total
}

func main() {
	fmt.Println(run([]int{10, 0, 20, 10}))
}
