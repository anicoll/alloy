// Package loop runs a sink over fresh buffers.
package loop

// Sink receives each buffer.
type Sink interface{ Take(b []byte) }

// Run calls s once per size.
func Run[S Sink](s S, sizes []int) int {
	total := 0
	for i, n := range sizes {
		b := make([]byte, n)
		for k := range b {
			b[k] = byte('a' + i)
		}
		s.Take(b)
		total = total*3 + int(b[0]) + n
	}
	return total
}
