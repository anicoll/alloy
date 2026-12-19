package storage

// Build returns a fresh allocation.
func Build(n int) []byte { return make([]byte, n) }

// First returns a slice aliasing its argument.
func First(data []byte) []byte { return data[:1] }

// Split returns two aliases of its argument (tuple return).
func Split(data []byte) ([]byte, []byte) { return data[:1], data[1:] }

// Pair returns a fresh allocation and an error (tuple return).
func Pair(n int) ([]byte, error) { return make([]byte, n), nil }

// Clone is generic and returns its argument.
func Clone[T any](s []T) []T { return s }

// Holder wraps a slice.
type Holder struct{ B []byte }

// Bytes is a method returning a view of the receiver's storage.
func (h *Holder) Bytes() []byte { return h.B }

// Put is a method that retains its argument in the receiver.
func (h *Holder) Put(b []byte) { h.B = b }
