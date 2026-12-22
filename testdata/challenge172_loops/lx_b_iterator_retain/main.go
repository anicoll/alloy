// lx_b_iterator_retain: the iterator yields its buffer and the consumer
// collects what it is given.
package main

import (
	"fmt"
	"iter"
)

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func rows(sizes []int) iter.Seq2[int, []byte] {
	return func(yield func(int, []byte) bool) {
		for i, n := range sizes {
			b := make([]byte, n)
			fill(b, byte('a'+7*i))
			if !yield(i, b) {
				return
			}
		}
	}
}

func main() {
	var got [][]byte
	for i, b := range rows([]int{4, 4, 4, 4}) {
		if i == 3 {
			break
		}
		got = append(got, b)
	}
	fmt.Printf("%s\n", got)
}
