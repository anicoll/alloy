// nx_g_external_test: the caller that keeps the slices is in the external test package.
// Analysed: ./nx_g_external_test. Run: go test ./nx_g_external_test.
// Package grow grows rows.
package grow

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
