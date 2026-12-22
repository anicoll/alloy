// gx_bytes_closure_retain: the loop is in a closure made by a generic function.
package main

import "fmt"

type text interface{ ~string | ~[]byte }

type raw []byte

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

func maker[T text]() func(sizes []int) []T {
	return func(sizes []int) []T {
		var out []T
		for i, n := range sizes {
			b := make([]byte, n)
			fill(b, byte('a'+i))
			out = append(out, T(b))
		}
		return out
	}
}

func main() {
	sizes := []int{6, 4, 5}
	fmt.Println(maker[string]()(sizes))
	for _, v := range maker[raw]()(sizes) {
		fmt.Println(string(v))
	}
}
