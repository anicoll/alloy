// lx_r_calleetransform_safe: callees read one member and write the other, and
// a continue skips some rounds.
package main

import "fmt"

func shift(dst, src []byte, k byte) {
	for i := range src {
		dst[len(src)-1-i] = src[i] + k
	}
}

func check(b []byte) int {
	t := 1
	for i := range b {
		t = (t*33 + int(b[i])) % 65521
	}
	return t
}

func main() {
	t := 0
	for i := range 6 {
		in := make([]byte, 4+i%3)
		out := make([]byte, 4+i%3)
		for j := range in {
			in[j] = byte(i*j + 1)
		}
		shift(out, in, byte(i))
		if check(in)%2 == 0 {
			t += check(out)
			continue
		}
		t ^= check(out) + check(in)
	}
	fmt.Println(t)
}
