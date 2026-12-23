// nx_g_lib_unseen_capacity: the sink passed by the unseen program looks past the length.
// Analysed: ./nx_g_lib_unseen_capacity/lib. Run: ./nx_g_lib_unseen_capacity/app.
// Package lib grows rows.
package lib

// Sink receives each row.
type Sink interface{ Put(b []byte) }

// Count counts.
type Count struct{ N int }

// Put counts.
func (c *Count) Put(b []byte) { c.N += len(b) }

// Each grows one buffer per row.
func Each(rows []string, s Sink) {
	for _, row := range rows {
		var buf []byte
		buf = append(buf, row...)
		buf = append(buf, '.')
		s.Put(buf)
	}
}

// Size uses Each with the harmless sink.
func Size(rows []string) int {
	c := &Count{}
	Each(rows, c)
	return c.N
}
