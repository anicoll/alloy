// ux_region_len_constants_safe: an integral complex constant and a float
// minimum are valid lengths: 70000 and 80000.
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
	for i := range sizes {
		a := make([]byte, 7e4+0i)
		b := make([]byte, min(8e4, 1e6))
		total = total*7 + len(a) + 3*len(b) + 1000*(tally(a)+tally(b))
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		total += (tally(a) - tally(b)) & 0xfff
	}
	return total
}

func main() {
	fmt.Println(run([]int{1, 2, 3}))
}
