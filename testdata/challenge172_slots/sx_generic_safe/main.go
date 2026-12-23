// sx_generic_safe: the generic container is only read between puts.
package main

import "fmt"

type box[T any] struct {
	tag T
	raw [2][]byte
}

func (b *box[T]) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	b.raw[i] = d
}

func (b *box[T]) Equal(i int, s string) bool { return string(b.raw[i]) == s }

func main() {
	b := &box[int]{tag: 3}
	c := &box[string]{tag: "t"}
	for _, s := range []string{"uno", "dos", "tr"} {
		b.Put(0, []byte(s))
		c.Put(1, []byte(s))
		fmt.Println(b.tag, c.tag, b.Equal(0, s), c.Equal(1, s), c.Equal(1, "uno"))
	}
}
