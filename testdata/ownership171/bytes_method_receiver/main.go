// The buffer is kept through a method receiver, not an argument.
package main

import "fmt"

var kept []token

type token []byte

func (t token) keep() { kept = append(kept, t) }

func main() {
	for i := range 3 {
		b := make([]byte, 3)
		b[0] = byte('a' + i)
		token(b).keep()
	}
	fmt.Printf("%q\n", kept)
}
