// lx_r_appendpast_safe: an append to the first member must move it and never
// write into the second.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func main() {
	for i, n := range []int{3, 4, 3} {
		a := make([]byte, n)
		b := make([]byte, n)
		fill(a, byte('a'+i))
		fill(b, byte('x'-i))
		c := append(a, '!', '?')
		c[0] = '#'
		fmt.Println(string(a), string(b), string(c))
	}
}
