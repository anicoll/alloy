// lx_r_choose_retain: the callee returns whichever argument is larger, and
// that result is kept.
package main

import "fmt"

func larger(a, b []byte) []byte {
	if a[0] > b[0] {
		return a
	}
	return b
}

func main() {
	keys := []string{"cx", "ay", "bz"}
	var kept [3][]byte
	for i, k := range keys {
		a := make([]byte, len(k))
		b := make([]byte, len(k))
		copy(a, k)
		b[0] = 'b' - 1
		kept[i] = larger(a, b)
	}
	fmt.Printf("%q\n", kept)
}
