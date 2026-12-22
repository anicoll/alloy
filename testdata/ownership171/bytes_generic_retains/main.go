// One instantiation copies the buffer, the other keeps it. Both are called.
package main

import "fmt"

type text interface{ ~string | ~[]byte }

func lines[T text](n int) (out []T) {
	for i := range n {
		b := make([]byte, n)
		b[0] = byte('a' + i)
		out = append(out, T(b))
	}
	return out
}

func main() { fmt.Printf("%q %q\n", lines[string](3), lines[[]byte](3)) }
