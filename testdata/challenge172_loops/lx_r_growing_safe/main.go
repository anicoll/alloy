// lx_r_growing_safe: the later round needs more room after its first member
// was carved and filled.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func main() {
	for i, n := range []int{2, 40, 3, 90} {
		a := make([]byte, 4)
		fill(a, byte('a'+i))
		b := make([]byte, n)
		c := make([]byte, n)
		fill(b, 'B')
		fill(c, 'C')
		b[0] = c[0]
		fmt.Println(string(a), b[0], c[n-1], len(b)+len(c))
	}
}
