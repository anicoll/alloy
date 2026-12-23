// cx_region_linked_safe: as the retain twin, but every possible destination is a local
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
		a := make([]byte, n)
		b := make([]byte, n+2)
		total += 7 * (tally(a) + tally(b))
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		total += tally(a)
		var l, spare cell
		l.next = &l
		if i == 0 {
			l.next = &spare
		}
		l.next.v = b
		total += tally(l.next.v)
	}
	return total*100000 + tally(root.v)
}

func main() {
	fmt.Println(run([]int{12, 9, 12, 12}))
}
