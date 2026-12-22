// The grown buffer is kept three calls down.
package main

import "fmt"

var kept [][]byte

func a(b []byte) { c(b) }
func c(b []byte) { d(b[:1]) }
func d(b []byte) { kept = append(kept, b) }

func main() {
	for i := range 3 {
		var b []byte
		b = append(b, byte('a'+i), 'x')
		a(b)
	}
	fmt.Printf("%q\n", kept)
}
