// calls_direct_safe: the buffer is read before it is written (must be zero)
// and only by callees that do not keep it.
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
		total += tally(b)
	}
	return total
}

func main() {
	fmt.Println(run([]int{40, 33, 48, 40}))
}
