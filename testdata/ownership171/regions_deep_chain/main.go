// One member of the cohort is kept three calls down.
package main

import "fmt"

var kept [][]byte

func a(b []byte) { c(b) }
func c(b []byte) { d(b) }
func d(b []byte) { kept = append(kept, b) }

func main() {
	n := 0
	for i := range 3 {
		x := make([]byte, i+2)
		y := make([]byte, i+2)
		x[0] = byte('a' + i)
		copy(y, x)
		a(y)
		n += int(x[0])
	}
	fmt.Printf("%q %d\n", kept, n)
}
