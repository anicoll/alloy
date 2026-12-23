// gx_bytes_reflect_retain: the []byte instance is called only through reflection.
package main

import (
	"fmt"
	"reflect"
)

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

func main() {
	sizes := []int{6, 4, 5}
	conv[string]{}.Each(sizes)
	m := reflect.ValueOf(conv[raw]{}).MethodByName("Each")
	m.Call([]reflect.Value{reflect.ValueOf(sizes)})
}
