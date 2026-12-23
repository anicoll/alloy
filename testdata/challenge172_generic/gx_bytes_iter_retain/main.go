// gx_bytes_iter_retain: a generic iterator yields the converted buffer.
package main

import (
	"fmt"
	"iter"
)

type text interface{ ~string | ~[]byte }

type raw []byte

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

type source[T text] struct{ sizes []int }

func (s source[T]) All() iter.Seq[T] {
	return func(yield func(T) bool) {
		for i, n := range s.sizes {
			b := make([]byte, n)
			fill(b, byte('a'+i))
			if !yield(T(b)) {
				return
			}
		}
	}
}

func main() {
	sizes := []int{6, 4, 5}
	for v := range (source[string]{sizes}).All() {
		fmt.Println(v)
	}
	var kept []raw
	for v := range (source[raw]{sizes}).All() {
		kept = append(kept, v)
	}
	for _, v := range kept {
		fmt.Println(string(v))
	}
}
