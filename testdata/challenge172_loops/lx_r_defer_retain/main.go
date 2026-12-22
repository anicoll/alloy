// lx_r_defer_retain: a deferred call per round prints both buffers in reverse
// order at the end.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func show(a, b []byte) { fmt.Println(string(a), string(b)) }

func run(sizes []int) {
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n+1)
		fill(a, byte('a'+4*i))
		fill(b, byte('A'+4*i))
		defer show(a, b)
	}
}

func main() { run([]int{2, 3, 2}) }
