// ux_bytes_plain_safe: control: the simplest documented shape; every round
// must read zeros first.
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
		total += 1000 * tally(b)
		fill(b, byte('a'+i))
		total = total*3 + tally(b)
	}
	return total
}

func main() {
	fmt.Println(run([]int{48, 40, 33, 48}))
}
