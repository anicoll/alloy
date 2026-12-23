// Only the test instantiates lines with a type that keeps the buffer.
package main

import "fmt"

type text interface{ ~string | ~[]byte }

func lines[T text](n int) (out []T) {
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

func main() { fmt.Printf("%q\n", lines[string](3)) }

// alloyReuseMaxRetain_0 bounds the buffer retained by an alloy-generated reuse loop.
const alloyReuseMaxRetain_0 = 1048576
