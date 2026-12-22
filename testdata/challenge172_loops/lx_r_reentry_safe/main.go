// lx_r_reentry_safe: the function calls itself between writing and reading its
// pair.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func tree(d int) string {
	s := ""
	for i := range 2 {
		l := make([]byte, d+1)
		r := make([]byte, d+2)
		fill(l, byte('a'+4*d+i))
		fill(r, byte('A'+4*d+i))
		if d > 0 {
			s += tree(d - 1)
		}
		s += string(l) + string(r) + " "
	}
	return s
}

func main() { fmt.Println(tree(1)) }
