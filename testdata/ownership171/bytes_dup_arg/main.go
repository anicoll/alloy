// The buffer is passed twice; only the second parameter is kept.
package main

import "fmt"

var kept [][]byte

func both(read, keep []byte) {
	if len(read) > 0 {
		kept = append(kept, keep)
	}
}

func main() {
	for i := range 3 {
		b := make([]byte, 3)
		b[0] = byte('a' + i)
		both(b, b)
	}
	fmt.Printf("%q\n", kept)
}
