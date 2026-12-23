// nx_r_external_test: the external test package passes a sink that keeps the first buffer.
// Analysed: ./nx_r_external_test. Run: go test ./nx_r_external_test.
// Package pair pairs buffers.
package pair

// Sink receives each pair.
type Sink interface{ Pair(a, b []byte) }

// Count counts.
type Count struct{ N int }

// Pair counts.
func (c *Count) Pair(a, b []byte) { c.N += len(a) + len(b) }

// Each hands two buffers per size to s.
func Each(sizes []int, s Sink) {
	for i, n := range sizes {
		a := make([]byte, n)
		b := make([]byte, n)
		for j := range a {
			a[j] = byte('a' + i)
			b[j] = byte('p' + i)
		}
		s.Pair(a, b)
	}
}

// Size uses Each with the harmless sink.
func Size(sizes []int) int {
	c := &Count{}
	Each(sizes, c)
	return c.N
}
