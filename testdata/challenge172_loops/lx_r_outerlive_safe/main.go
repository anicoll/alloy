// lx_r_outerlive_safe: the outer pair stays live while the inner loop makes
// and drops its own buffers.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func sum(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

func main() {
	for i := range 3 {
		a := make([]byte, i+2)
		b := make([]byte, 4)
		fill(a, byte('a'+i))
		fill(b, byte('n'+i))
		t := 0
		for j := range 3 {
			x := make([]byte, j+3)
			y := make([]byte, j+1)
			fill(x, byte(i))
			fill(y, byte(j))
			t += sum(x) * sum(y)
		}
		fmt.Println(string(a), string(b), t)
	}
}
