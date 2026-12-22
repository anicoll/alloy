// Only the test instantiates lines with a type that keeps the buffer.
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

func main() { fmt.Printf("%q\n", lines[string](3)) }
