// gx_bytes_mutualrec_safe: mutually recursive generics with swapped type arguments, both copying.
package main

import "fmt"

type text interface{ ~string | ~[]byte }

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

type name string

func ping[A, B text](depth int, sizes []int) {
	var out []A
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		out = append(out, A(b))
	}
	for _, v := range out {
		fmt.Println(depth, string(v))
	}
	if depth > 0 {
		pong[A, B](depth-1, sizes)
	}
}

func pong[A, B text](depth int, sizes []int) { ping[B, A](depth, sizes) }

func main() {
	ping[string, name](1, []int{6, 4, 5})
}
