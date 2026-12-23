// cx_region_loadback_retain: the store that keeps the value takes it from a load through
// a pointer to one of two locals.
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

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+2)
		total += 7 * (tally(a) + tally(b))
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		total += tally(a)
		var tmp, none []byte
		tmp = b
		q := &none
		if i < 2 {
			q = &tmp
		}
		if i == 0 {
			d := &kept
			*d = *q
		}
		total += tally(tmp)
	}
	return total*100000 + tally(kept)
}

func main() {
	fmt.Println(run([]int{12, 9, 12, 12}))
}
