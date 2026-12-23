// lx_r_variadic_retain: the implicit slice of a variadic call is returned and
// keeps all three buffers.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func group(bs ...[]byte) [][]byte { return bs }

func main() {
	var all [][][]byte
	for i, n := range []int{1, 2} {
		a := make([]byte, n)
		b := make([]byte, n+1)
		c := make([]byte, n+2)
		fill(a, byte('a'+i))
		fill(b, byte('h'+i))
		fill(c, byte('p'+i))
		all = append(all, group(a, b, c))
	}
	fmt.Printf("%s\n", all)
}
