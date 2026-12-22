// gx_bytes_arrayset_retain: the type set mixes an array, which copies, with a pointer to an array, which does not.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

func firsts[T [4]byte | *[4]byte](sizes []int) []T {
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
	for _, a := range firsts[[4]byte](sizes) {
		fmt.Println(string(a[:]))
	}
	f := firsts[*[4]byte]
	for _, p := range f(sizes) {
		fmt.Println(string(p[:]))
	}
}
