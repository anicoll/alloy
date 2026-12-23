// lx_r_foundbreak_safe: the member read after the loop belongs to the round
// that ended it, so nothing overwrites it.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func main() {
	var found []byte
	for i, n := range []int{3, 4, 5, 6} {
		a := make([]byte, n)
		b := make([]byte, n)
		fill(a, byte(i))
		fill(b, byte('a'+3*i))
		if a[0] == 2 {
			found = b
			break
		}
	}
	fmt.Println(string(found))
}
