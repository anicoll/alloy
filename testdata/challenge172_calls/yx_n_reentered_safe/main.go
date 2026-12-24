// yx_n_reentered_safe: a buffer is read after the same loop has made and dropped others in a deeper call.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func walk(depth, n int) int {
	t := 0
	for i := range 2 {
		b := make([]byte, n)
		fill(b, byte('a'+8*depth+2*i))
		if depth > 0 {
			t += walk(depth-1, n+1)
		}
		t = 3*t + int(b[3])
	}
	return t
}

func main() { fmt.Println(walk(2, 4)) }
