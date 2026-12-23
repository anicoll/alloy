// Package kv is a table with a fixed number of rows.
package kv

type Table struct {
	rows [2][]byte
}

func (t *Table) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	t.rows[i] = d
}

// Get returns a copy of row i.
func (t *Table) Get(i int) []byte {
	out := make([]byte, len(t.rows[i]))
	copy(out, t.rows[i])
	return out
}
