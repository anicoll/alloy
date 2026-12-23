// cx_bytes_retvalue_retain: a callee returns the buffer by way of a pointer to one of its
// locals, and the result is kept.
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

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		total += 7 * tally(b)
		fill(b, byte('a'+i))
		w := pass(b, i)
		if i == 0 {
			kept = w
		}
		total += tally(w)
	}
	return total*100000 + tally(kept)
}

func main() {
	fmt.Println(run([]int{40, 33, 40, 40}))
}
