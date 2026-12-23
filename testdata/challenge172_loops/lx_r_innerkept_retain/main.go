// lx_r_innerkept_retain: an outer buffer frames each row while the inner loop
// keeps one of its two buffers per column.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func main() {
	var kept [][]byte
	for i := range 2 {
		for j := range 3 {
			tmp := make([]byte, j+2)
			key := make([]byte, 2)
			fill(tmp, byte(j))
			key[0], key[1] = byte('0'+i), '0'+tmp[0]
			kept = append(kept, key)
		}
	}
	fmt.Printf("%s\n", kept)
}
