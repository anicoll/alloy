// sx_elemptrfield_retain: the cursor holds a pointer to one byte of the old
// value.
package main

import "fmt"

type text struct {
	ln [2][]byte
}

func (t *text) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	t.ln[i] = d
}

type cursor struct{ at *byte }

func (t *text) Seek(i, off int) cursor { return cursor{&t.ln[i][off]} }

func main() {
	t := &text{}
	t.Put(1, []byte("pqrs"))
	cur := t.Seek(1, 2)
	t.Put(1, []byte("0000"))
	fmt.Println(string(rune(*cur.at)), string(t.ln[1]))
}
