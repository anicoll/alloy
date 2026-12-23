// region_overflow_safe: the combined size jumps in the middle of an iteration.
// The first member is written before and read after the second is made.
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
		fill(a, byte('a'+i))
		b := make([]byte, n*n)
		fill(b, byte('n'+i))
		total = total*3 + tally(a) - tally(b)
	}
	return total
}

func main() {
	fmt.Println(run([]int{2, 40, 3, 120, 0, 7}))
}
