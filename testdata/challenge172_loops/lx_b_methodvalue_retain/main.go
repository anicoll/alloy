// lx_b_methodvalue_retain: a method value binds a copy of the receiver, which
// holds the buffer.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

type view struct {
	b []byte
	k int
}

func (v view) at() byte { return v.b[v.k] }

func getters(n int) []func() byte {
	var fs []func() byte
	for i := range 4 {
		b := make([]byte, n)
		fill(b, byte('a'+4*i))
		fs = append(fs, view{b, i}.at)
	}
	return fs
}

func main() {
	for _, f := range getters(6) {
		fmt.Printf("%c", f())
	}
	fmt.Println()
}
