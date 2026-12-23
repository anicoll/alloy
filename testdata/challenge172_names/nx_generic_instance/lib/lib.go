// nx_generic_instance: the library instantiates Each with a counting type; the program instantiates it with one that keeps.
// Analysed: ./nx_generic_instance/lib. Run: ./nx_generic_instance/app.
// Package lib has a generic loop.
package lib

// Sink receives each row.
type Sink interface{ Put(b []byte) }

// Count counts.
type Count struct{ N *int }

// Put counts.
func (c Count) Put(b []byte) { *c.N += len(b) }

// Each hands one buffer per size to s.
func Each[S Sink](sizes []int, s S) {
	for i, n := range sizes {
		buf := make([]byte, n)
		for j := range buf {
			buf[j] = byte('a' + i)
		}
		s.Put(buf)
	}
}

// Size uses Each with the harmless sink.
func Size(sizes []int) (n int) {
	Each(sizes, Count{&n})
	return n
}
