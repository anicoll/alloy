// gx_bytes_methodexpr_retain: the []byte instance is reached through a method expression returned by a function.
package main

import "fmt"

type text interface{ ~string | ~[]byte }

type raw []byte

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

// conv keeps T(b) for every buffer: a string conversion copies the bytes, a
// []byte conversion shares the storage.
type conv[T text] struct{}

func (conv[T]) Each(sizes []int) {
	var out []T
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		out = append(out, T(b))
	}
	for _, v := range out {
		fmt.Println(string(v))
	}
}

func pick() func(conv[raw], []int) { return conv[raw].Each }

func main() {
	sizes := []int{6, 4, 5}
	conv[string]{}.Each(sizes)
	pick()(conv[raw]{}, sizes)
}
