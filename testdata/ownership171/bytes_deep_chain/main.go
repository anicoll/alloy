// The buffer is kept five calls down.
package main

import "fmt"

var kept [][]byte

func a(b []byte)        { c(b[:2]) }
func c(b []byte)        { d(0, b) }
func d(_ int, b []byte) { e(b) }
func e(b []byte)        { f(b) }
func f(b []byte)        { kept = append(kept, b) }

func main() {
	for i := range 3 {
		b := make([]byte, 3)
		b[0] = byte('a' + i)
		a(b)
	}
	fmt.Printf("%q\n", kept)
}
