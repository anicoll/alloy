// sx_subcap_retain: the accessor returns a field with its own length and
// capacity inside the old value.
package main

import "fmt"

type table struct {
	rows [2][]byte
}

func (t *table) SetRow(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	t.rows[i] = d
}

func (t *table) Col(r, from, to int) []byte { return t.rows[r][from:to:to] }

func main() {
	t := &table{}
	t.SetRow(0, []byte("id=42;ok"))
	col := t.Col(0, 3, 5)
	t.SetRow(0, []byte("id=77;no"))
	more := append(col, '!')
	fmt.Println(len(col), cap(col), string(col), string(more))
}
