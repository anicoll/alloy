// lx_r_closure_retain: one closure per round captures the second buffer.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func main() {
	var fs []func(int) byte
	for i, n := range []int{4, 5, 4} {
		a := make([]byte, n)
		b := make([]byte, 2*n)
		fill(a, 1)
		fill(b, byte('a'+5*i))
		b[0] = '0' + a[0]
		fs = append(fs, func(k int) byte { return b[k] })
	}
	for _, f := range fs {
		fmt.Printf("%c%c ", f(0), f(3))
	}
	fmt.Println()
}
