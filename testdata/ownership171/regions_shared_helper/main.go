// As bytes_shared_helper, for one member of a cohort of three. The other two may
// have a buffer each, but the cohort may not share a slab.
package main

import "fmt"

var kept []byte

func same(b []byte) []byte { return b }

func main() {
	n := 0
	for i := range 3 {
		a := make([]byte, i+1)
		b := make([]byte, i+1)
		c := make([]byte, i+1)
		a[0] = byte(i)
		copy(b, same(a))
		copy(c, b)
		n += int(a[0]) + int(b[0]) + int(c[0])
	}
	kept = same([]byte("abc"))
	fmt.Println(n, string(kept))
}
