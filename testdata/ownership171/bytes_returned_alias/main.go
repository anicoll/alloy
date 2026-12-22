// A callee hands the buffer back and the result is kept.
package main

import "fmt"

func trim(b []byte) []byte { return b[:2] }

func main() {
	var kept [3][]byte
	for i := range 3 {
		b := make([]byte, 3)
		b[0] = byte('a' + i)
		kept[i] = trim(b)
	}
	fmt.Printf("%q\n", kept)
}
