// lx_b_panicprevious_retain: the panic in round 2 carries the buffer of round
// 1, which recover returns to the caller.
package main

import "fmt"

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func run(sizes []int) (got []byte) {
	defer func() { got = recover().([]byte) }()
	var prev, cur []byte
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+8*i))
		prev, cur = cur, b
		if i == 2 {
			panic(prev)
		}
	}
	return cur
}

func main() {
	fmt.Println(string(run([]int{4, 4, 4, 4})))
}
