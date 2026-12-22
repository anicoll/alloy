// One member is kept only through an element address used as a map key.
package main

import "fmt"

var at = map[*byte]int{}

func note(b []byte, i int) { at[&b[0]] = i }

func main() {
	n := 0
	for i := range 3 {
		x := make([]byte, i+2)
		y := make([]byte, i+2)
		x[0] = byte('a' + i)
		copy(y, x)
		note(y, i)
		n += int(x[0])
	}
	fmt.Println(len(at), n)
}
