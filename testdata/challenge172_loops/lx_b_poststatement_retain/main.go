// lx_b_poststatement_retain: the buffer reaches the next round only through
// the post statement of the loop.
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
	sizes := []int{4, 5, 6, 4}
	var last, cur []byte
	t := 0
	for i := 0; i < len(sizes); i, last = i+1, cur {
		b := make([]byte, sizes[i])
		b[0] = byte(i + 1)
		t = t*10 + sum(last)
		cur = b
	}
	fmt.Println(t, sum(last))
}
