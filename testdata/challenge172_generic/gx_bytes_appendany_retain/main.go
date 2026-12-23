// gx_bytes_appendany_retain: the converted buffer is boxed before it is kept.
package main

import "fmt"

type text interface{ ~string | ~[]byte }

type raw []byte

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

type boxer[T text] struct{ all []any }

func (x *boxer[T]) add(sizes []int) {
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+i))
		x.all = append(x.all, any(T(b)))
	}
}

type adder interface{ add(sizes []int) }

func main() {
	sizes := []int{6, 4, 5}
	s := &boxer[string]{}
	s.add(sizes)
	fmt.Println(s.all...)
	r := &boxer[raw]{}
	var a adder = r
	a.add(sizes)
	for _, v := range r.all {
		fmt.Println(string(v.(raw)))
	}
}
