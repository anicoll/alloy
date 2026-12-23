// lx_b_recoverrerun_safe: a panic abandons the loop half way and a second call
// must still see zeroed buffers.
package main

import "fmt"

func sum(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

func run(sizes []int, bad int) (t int) {
	defer func() {
		if recover() != nil {
			t = -t
		}
	}()
	for i, n := range sizes {
		b := make([]byte, n)
		t = t*3 + sum(b) + n
		b[0] = 200
		if i == bad {
			b[n] = 1
		}
	}
	return t
}

func main() { fmt.Println(run([]int{5, 5, 5}, 1), run([]int{5, 5, 5}, 9)) }
