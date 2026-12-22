// lx_b_samelinesecond_retain: the second of two buffers made on one line is
// kept, the first is not.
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
	sizes := []int{4, 4, 4}
	var kept [][]byte
	t := 0
	for i, n := range sizes {
		a, b := make([]byte, n), make([]byte, n)
		fill(a, byte(i))
		fill(b, byte('a'+5*i))
		t += sum(a)
		kept = append(kept, b)
	}
	fmt.Printf("%d %s\n", t, kept)
}
