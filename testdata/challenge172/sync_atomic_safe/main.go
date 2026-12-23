// sync_atomic_safe: a copy of the first buffer is published atomically.
package main

import (
	"fmt"
	"sync/atomic"
)

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

func run(sizes []int) int {
	var last atomic.Pointer[[]byte]
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		c := append([]byte{}, b...)
		last.CompareAndSwap(nil, &c)
		total += tally(b)
	}
	return total + 100000*tally(*last.Load())
}

func main() { fmt.Println(run([]int{6, 5, 6})) }
