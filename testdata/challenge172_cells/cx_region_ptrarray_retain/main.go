// cx_region_ptrarray_retain: the destination is loaded from an array of pointers by a
// run-time index.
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
		var tmp []byte
		ds := [2]*[]byte{out, &tmp}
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
