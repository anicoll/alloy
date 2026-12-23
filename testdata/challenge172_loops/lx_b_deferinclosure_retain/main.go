// lx_b_deferinclosure_retain: the loop is inside a function literal, whose
// deferred calls read every buffer when it returns.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func main() {
	var out []string
	run := func(sizes []int) {
		for i, n := range sizes {
			b := make([]byte, n)
			fill(b, byte('a'+3*i))
			defer func(tail []byte) { out = append(out, string(tail)) }(b[1:])
		}
	}
	run([]int{4, 3, 5})
	fmt.Println(out)
}
