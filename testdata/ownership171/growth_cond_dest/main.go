// The grown buffer is stored through a pointer to a local variable or to a
// package variable.
package main

import "fmt"

var kept []byte

func keep(b []byte, c bool) int {
	cur := b
	dst := &cur
	if c {
		dst = &kept
	}
	*dst = cur
	return len(cur)
}

func main() {
	for i := range 4 {
		var b []byte
		b = append(b, byte('a'+i), 'x')
		if i > 0 {
			fmt.Print(string(kept), " ")
		}
		keep(b, i >= 0)
	}
	fmt.Println()
}
