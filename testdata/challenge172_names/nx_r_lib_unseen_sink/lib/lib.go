// nx_r_lib_unseen_sink: only the library is analysed; the program passes a sink that keeps the second buffer.
// Analysed: ./nx_r_lib_unseen_sink/lib. Run: ./nx_r_lib_unseen_sink/app.
// Package lib pairs buffers.
package lib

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
