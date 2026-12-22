// Package lib keeps the buffer only in an instantiation its importer makes.
package lib

type text interface{ ~string | ~[]byte }

// Lines returns one line for each number below n.
func Lines[T text](n int) (out []T) {
	for i := range n {
		b := make([]byte, n)
		b[0] = byte('a' + i)
		out = append(out, T(b))
	}
	return out
}

// Strings is the instantiation the package itself uses.
func Strings(n int) []string { return Lines[string](n) }
