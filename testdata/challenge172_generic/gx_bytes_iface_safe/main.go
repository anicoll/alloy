// gx_bytes_iface_safe: instances reached through an interface value all copy.
package main

import "fmt"

type text interface{ ~string | ~[]byte }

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

type runner interface{ Each(sizes []int) }

type name string

func main() {
	sizes := []int{6, 4, 5}
	for _, r := range []runner{conv[string]{}, conv[name]{}} {
		r.Each(sizes)
	}
}
