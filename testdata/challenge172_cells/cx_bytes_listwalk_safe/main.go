// cx_bytes_listwalk_safe: as the retain twin, but every possible destination is a local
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

type cell struct {
	v    []byte
	next *cell
}

var root cell

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		total += 7 * tally(b)
		fill(b, byte('a'+i))
		var spare cell
		head := cell{next: &spare}
		c := &head
		for j := i; j < 1; j++ {
			c = c.next
		}
		c.v = b
		total += tally(c.v)
	}
	return total*100000 + tally(root.v)
}

func main() {
	fmt.Println(run([]int{40, 33, 40, 40}))
}
