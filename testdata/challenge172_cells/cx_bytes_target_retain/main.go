// cx_bytes_target_retain: a recursion that swaps its two arguments returns the
// destination; the buffer is not passed to it.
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

var shelf [3][]byte

// target swaps its candidates on every level and returns the first at the end.
func target(a, b *[]byte, k int) *[]byte {
	if k == 0 {
		return a
	}
	return target(b, a, k-1)
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		total += 7 * tally(b)
		fill(b, byte('a'+i))
		var tmp []byte
		d := target(&tmp, &shelf[1], 1+min(i, 1))
		*d = b
		total += tally(*d)
	}
	return total*100000 + tally(shelf[1])
}

func main() {
	fmt.Println(run([]int{40, 33, 40, 40}))
}
