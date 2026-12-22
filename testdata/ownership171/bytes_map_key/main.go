// The buffer is kept only through an element address used as a map key.
package main

import "fmt"

var at = map[*byte]int{}

func note(b []byte, i int) { at[&b[0]] = i }

func main() {
	for i := range 3 {
		b := make([]byte, 3)
		b[0] = byte('a' + i)
		note(b, i)
	}
	fmt.Println(len(at))
}
