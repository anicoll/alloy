// cf_bounds_safe: the third round indexes out of range and nothing recovers.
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
		b := make([]byte, n)
		fill(b, byte('a'+i))
		total += tally(b)
		fmt.Println(total)
		total += int(b[34])
	}
	return total
}

func main() {
	fmt.Println(run([]int{40, 35, 10, 40}))
}
