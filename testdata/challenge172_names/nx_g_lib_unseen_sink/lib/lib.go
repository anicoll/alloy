// nx_g_lib_unseen_sink: only the library is analysed; the program passes a sink that keeps every slice.
// Analysed: ./nx_g_lib_unseen_sink/lib. Run: ./nx_g_lib_unseen_sink/app.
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
