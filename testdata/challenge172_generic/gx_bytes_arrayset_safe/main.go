// gx_bytes_arrayset_safe: the type set holds only an array and a string, both of which copy.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

type short interface{ ~[4]byte | ~string }

type head [4]byte

func firsts[T short](sizes []int) []T {
	var out []T
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		out = append(out, T(b))
	}
	return out
}

func main() {
	sizes := []int{6, 4, 5}
	for _, a := range firsts[head](sizes) {
		fmt.Println(string(a[:]))
	}
	f := firsts[string]
	for _, s := range f(sizes) {
		fmt.Println(s)
	}
}
