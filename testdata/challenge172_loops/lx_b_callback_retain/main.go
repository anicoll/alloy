// lx_b_callback_retain: the callback passed to the producer saves the longest
// buffer.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func each(sizes []int, f func([]byte)) {
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+2*i))
		f(b)
	}
}

func main() {
	var best []byte
	each([]int{3, 7, 7, 2}, func(b []byte) {
		if len(b) > len(best) {
			best = b
		}
	})
	fmt.Println(string(best))
}
