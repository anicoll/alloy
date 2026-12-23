// Package lib keeps the buffer only in an instantiation its importer makes.
package lib

type text interface{ ~string | ~[]byte }

// Lines returns one line for each number below n.
func Lines[T text](n int) (out []T) {
	var alloyReuseStorage []byte
	for i := range n {
		alloyReuseN := n
		var b []byte
		if alloyReuseN >= 0 && alloyReuseN <= alloyReuseMaxRetain_0 {
			if alloyReuseStorage == nil || cap(alloyReuseStorage) < int(alloyReuseN) {
				alloyReuseStorage = make([]byte, alloyReuseN)
			}
			b = alloyReuseStorage[:alloyReuseN:alloyReuseN]
			for alloyReuseI := range b {
				b[alloyReuseI] = 0
			}
		} else {
			b = make([]byte, alloyReuseN)
		}
		b[0] = byte('a' + i)
		out = append(out, T(b))
	}
	return out
}

// Strings is the instantiation the package itself uses.
func Strings(n int) []string { return Lines[string](n) }

// alloyReuseMaxRetain_0 bounds the buffer retained by an alloy-generated reuse loop.
const alloyReuseMaxRetain_0 = 1048576
