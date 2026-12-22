// cx_region_relay_safe: as the retain twin, but every possible destination is a local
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

// pass returns v by way of a pointer to one of two locals.
func pass(v []byte, i int) []byte {
	tmp := v
	var none []byte
	d := &none
	if i < 3 {
		d = &tmp
	}
	return *d
}

func relay(v []byte, i int) []byte { return pass(v, i) }

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+2)
		total += 7 * (tally(a) + tally(b))
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		total += tally(a)
		total += tally(relay(b, 5-i))
		if i == 0 {
			total += len(relay(b, 1))
		}
	}
	return total*100000 + tally(kept)
}

func main() {
	fmt.Println(run([]int{12, 9, 12, 12}))
}
