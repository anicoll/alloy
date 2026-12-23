// lx_r_sameline_retain: both buffers are made on one line and only the right
// one is kept.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func main() {
	var kept [][]byte
	x := byte(0)
	for i, n := range []int{3, 3, 3} {
		l, r := make([]byte, n), make([]byte, n)
		fill(l, byte(i))
		fill(r, byte('a'+8*i))
		x += l[2]
		kept = append(kept, r)
	}
	fmt.Printf("%d %s\n", x, kept)
}
