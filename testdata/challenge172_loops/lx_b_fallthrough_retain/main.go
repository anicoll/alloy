// lx_b_fallthrough_retain: only the case reached by fallthrough stores the
// buffer.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func main() {
	sizes := []int{3, 4, 3, 5}
	var held [][]byte
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+4*i))
		switch i {
		case 1:
			b[0] = '1'
			fallthrough
		case 2:
			held = append(held, b)
		default:
			b[0] = 0
		}
	}
	fmt.Printf("%s\n", held)
}
