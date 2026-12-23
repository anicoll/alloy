// A callee hands the grown buffer back and the result is kept.
package main

import "fmt"

func same(b []byte) []byte { return b }

func main() {
	var kept [3][]byte
	for i := range 3 {
		var b []byte
		b = append(b, byte('a'+i), 'x')
		kept[i] = same(b)
	}
	fmt.Printf("%q\n", kept)
}
