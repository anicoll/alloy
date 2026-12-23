// lx_b_copyheaders_retain: copy moves the slice header, not the bytes, into a
// longer-lived row table.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func main() {
	sizes := []int{4, 4, 4}
	rows := make([][]byte, 3)
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+7*i))
		one := [1][]byte{b}
		copy(rows[i:], one[:])
	}
	fmt.Printf("%s\n", rows)
}
