// lx_r_encode_safe: a source and a destination buffer of different sizes are
// both dead at the end of the round.
package main

import "fmt"

func main() {
	const digits = "0123456789abcdef"
	for _, w := range []string{"go", "alloy", "", "x"} {
		src := make([]byte, len(w))
		dst := make([]byte, 2*len(w))
		copy(src, w)
		for i, c := range src {
			dst[2*i] = digits[c>>4]
			dst[2*i+1] = digits[c&15]
		}
		fmt.Println(string(dst), len(src))
	}
}
