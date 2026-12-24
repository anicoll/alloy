// yx_n_calleepart_safe: the first of two calls in round 1 keeps a copy of a part of the buffer.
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

var kept []byte

func look(b []byte, keep bool) int {
	if keep {
		kept = append([]byte{}, b[1:3]...)
	}
	return len(b) + int(b[0])
}

func run(sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+4*i))
		total += look(b, i == 1)
		total += look(b, false)
	}
	return total
}

func main() {
	fmt.Println(run([]int{5, 6, 3, 4}))
	fmt.Println(sum(kept))
}
