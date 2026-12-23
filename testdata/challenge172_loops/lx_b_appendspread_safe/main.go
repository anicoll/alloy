// lx_b_appendspread_safe: append with the buffer as its spread argument copies
// the bytes.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func main() {
	sizes := []int{3, 5, 1}
	var dst []byte
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+6*i))
		dst = append(dst, b...)
		dst = append(dst, b[n-1])
	}
	fmt.Println(string(dst))
}
