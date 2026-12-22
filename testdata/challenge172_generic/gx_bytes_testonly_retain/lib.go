// gx_bytes_testonly_retain: only the external test file uses []byte.
// Package lib holds a generic loop used with several type arguments.
package lib

// Text is a string or a byte slice.
type Text interface{ ~string | ~[]byte }

// Batch converts one fresh buffer per size.
type Batch[T Text] struct{ Out []T }

// Run keeps T(b): a copy for a string, the buffer itself for a byte slice.
func (x *Batch[T]) Run(sizes []int) {
	for i, n := range sizes {
		b := make([]byte, n)
		for j := range b {
			b[j] = byte('a' + i)
		}
		x.Out = append(x.Out, T(b))
	}
}

// Names is the only use outside the tests.
func Names(sizes []int) []string {
	x := &Batch[string]{}
	x.Run(sizes)
	return x.Out
}
