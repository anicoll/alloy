// sx_iterbody_retain: the iterator yields slot headers, and the loop body puts
// before it reads the yielded one.
package main

import (
	"fmt"
	"iter"
)

type ring struct {
	ent [3][]byte
}

func (r *ring) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	r.ent[i] = d
}

func (r *ring) All() iter.Seq2[int, []byte] {
	return func(yield func(int, []byte) bool) {
		for i := range r.ent {
			if !yield(i, r.ent[i]) {
				return
			}
		}
	}
}

func main() {
	r := &ring{}
	for i, s := range []string{"red", "tan", "sky"} {
		r.Put(i, []byte(s))
	}
	for i, v := range r.All() {
		r.Put(i, []byte{'#', byte('0' + i)})
		fmt.Println(i, string(v), string(r.ent[i]))
	}
}
