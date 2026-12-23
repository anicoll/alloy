// nx_two_mains_first: the program that was analysed: its sink only counts.
// Analysed: ./nx_two_mains_first/.... Run: ./nx_two_mains_first/cmd/a.
// Package lib is analysed without all of its callers.
package lib

// Sink receives each row.
type Sink interface{ Put(b []byte) }

// Count is the only Sink in this package.
type Count struct{ N int }

// Put counts.
func (c *Count) Put(b []byte) { c.N += len(b) }

// Each hands one buffer per size to s.
func Each(sizes []int, s Sink) {
	for i, n := range sizes {
		buf := make([]byte, n)
		t0 := buf[0]
		s.Put(buf[:t0])
		for j := range buf {
			buf[j] = byte('a' + i)
		}
		s.Put(buf)
	}
}

// Size uses Each with the harmless sink.
func Size(sizes []int) int {
	c := &Count{}
	Each(sizes, c)
	return c.N
}
