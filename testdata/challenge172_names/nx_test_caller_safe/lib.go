// nx_test_caller_safe: the test calls the package but its sink copies.
// Analysed: ./nx_test_caller_safe. Run: go test ./nx_test_caller_safe.
// Package keep is analysed without all of its callers.
package keep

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
		for j := range buf {
			buf[j] += byte('a' + i)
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
