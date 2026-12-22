// Package lib has a generic loop that two programs instantiate.
package lib

// Log collects lines.
type Log[T string | []byte] struct{ Lines []T }

// Run adds n lines. For []byte it keeps every buffer.
func (l *Log[T]) Run(n int) {
	for i := range n {
		b := make([]byte, n)
		b[0] = byte('a' + i)
		l.Lines = append(l.Lines, T(b))
	}
}
