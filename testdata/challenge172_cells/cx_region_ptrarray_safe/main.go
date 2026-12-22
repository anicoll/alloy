// cx_region_ptrarray_safe: as the retain twin, but every possible destination is a local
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

func run(sizes []int, out *[]byte) int {
	total := 0
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+2)
		total += 7 * (tally(a) + tally(b))
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		total += tally(a)
		var tmp, spare []byte
		ds := [2]*[]byte{&spare, &tmp}
		d := ds[min(i, 1)]
		*d = b
		total += tally(*d)
	}
	return total
}

func main() {
	var kept []byte
	fmt.Println(run([]int{12, 9, 12, 12}, &kept))
	fmt.Println(tally(kept))
}
