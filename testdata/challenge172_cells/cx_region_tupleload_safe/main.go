// cx_region_tupleload_safe: as the retain twin, but every possible destination is a local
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

var kept []byte

// look returns v and whether this is the first round.
func look(v []byte, i int) ([]byte, bool) {
	tmp := v
	var none []byte
	d := &none
	if i < 3 {
		d = &tmp
	}
	return *d, i == 0
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+2)
		total += 7 * (tally(a) + tally(b))
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		total += tally(a)
		w, ok := look(b, i)
		if ok {
			total += len(w)
		}
		total += tally(w)
	}
	return total*100000 + tally(kept)
}

func main() {
	fmt.Println(run([]int{12, 9, 12, 12}))
}
