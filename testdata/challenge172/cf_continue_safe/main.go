// cf_continue_safe: some iterations end at a continue after reading the buffer.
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
		if i%2 == 1 {
			total += 1000 * tally(b)
			continue
		}
		fill(b, byte('a'+i))
		total += tally(b)
	}
	return total
}

func main() {
	fmt.Println(run([]int{40, 33, 38, 40}))
}
