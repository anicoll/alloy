// cx_region_receiver_safe: as the retain twin, but every possible destination is a local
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

type box struct{ v []byte }

func (x *box) set(v []byte) { x.v = v }

var root box

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+2)
		total += 7 * (tally(a) + tally(b))
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		total += tally(a)
		var l, spare box
		x := &l
		if i == 0 {
			x = &spare
		}
		x.set(b)
		total += tally(x.v)
	}
	return total*100000 + tally(root.v)
}

func main() {
	fmt.Println(run([]int{12, 9, 12, 12}))
}
