// lx_r_alternating_retain: even rounds keep the first buffer and odd rounds
// keep the second.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func main() {
	var kept [][]byte
	for i, n := range []int{4, 4, 4, 4} {
		a := make([]byte, n)
		b := make([]byte, n)
		fill(a, byte('a'+5*i))
		fill(b, byte('A'+5*i))
		if i%2 == 0 {
			kept = append(kept, a)
		} else {
			kept = append(kept, b)
		}
	}
	fmt.Printf("%s\n", kept)
}
