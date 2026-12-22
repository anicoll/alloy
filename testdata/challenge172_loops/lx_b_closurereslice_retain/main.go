// lx_b_closurereslice_retain: the closure captures a short tail of the buffer
// and runs after the loop.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func tails(sizes []int) (fs []func() string) {
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+3*i))
		t := b[n-2:]
		fs = append(fs, func() string { return string(t) })
	}
	return
}

func main() {
	for _, f := range tails([]int{5, 7, 6}) {
		fmt.Println(f())
	}
}
