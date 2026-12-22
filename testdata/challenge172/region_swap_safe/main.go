// region_swap_safe: the members swap names and die in the iteration.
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
		b := make([]byte, n+2)
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		a, b = b, a
		total = total*3 + tally(a) - tally(b)
	}
	return total
}

func main() {
	fmt.Println(run([]int{6, 6, 6, 6}))
}
