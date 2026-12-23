// lx_b_namedconversion_retain: converting to a named slice type with methods
// shares the storage.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

type raw []byte

func (r raw) text() string { return "<" + string(r) + ">" }

func main() {
	sizes := []int{2, 3, 2}
	var parts []raw
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('t'-6*i))
		parts = append(parts, raw(b))
	}
	for _, p := range parts {
		fmt.Print(p.text())
	}
	fmt.Println()
}
