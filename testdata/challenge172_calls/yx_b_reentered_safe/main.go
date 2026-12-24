// yx_b_reentered_safe: nothing keeps a buffer, but a buffer is read after the same loop has run in a deeper call, so one storage for the site would be wrong; one for each call is right.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func walk(depth int, out *[][]byte) int {
	t := 0
	for i := range 2 {
		b := make([]byte, 4)
		fill(b, byte('a'+8*depth+2*i))
		if depth > 0 {
			t += walk(depth-1, out)
		}
		t += int(b[3])
		if depth == 1 {
			*out = append(*out, []byte{b[0]})
		}
	}
	return t
}

func main() {
	var out [][]byte
	fmt.Println(walk(2, &out))
	for _, o := range out {
		fmt.Println(string(o))
	}
}
