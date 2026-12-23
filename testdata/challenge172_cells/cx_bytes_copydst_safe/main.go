// cx_bytes_copydst_safe: as the retain twin, but every possible destination is a local
// that dies in the same round.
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

var shelf [1][]byte

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		total += 7 * tally(b)
		fill(b, byte('a'+i))
		var loc, spare [1][]byte
		d := loc[:]
		if i == 0 {
			d = spare[:]
		}
		copy(d, [][]byte{b})
		total += tally(d[0])
	}
	return total*100000 + tally(shelf[0])
}

func main() {
	fmt.Println(run([]int{40, 33, 40, 40}))
}
