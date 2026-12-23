// lx_r_threesizes_safe: three buffers of different sizes are read before and
// after they are written.
package main

import "fmt"

func sum(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

func main() {
	t := 0
	for i := 0; i < 5; i++ {
		a := make([]byte, 3+i)
		b := make([]byte, 9-i)
		c := make([]byte, 5)
		t = t*3 + sum(a) + sum(b) + sum(c)
		for j := range a {
			a[j] = byte(j + i)
		}
		for j := range b {
			b[j] = byte(2 * j)
		}
		c[i] = 100
		t += sum(a) + 2*sum(b) + 3*sum(c)
	}
	fmt.Println(t)
}
