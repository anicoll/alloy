package main

import "fmt"

// The grown slice is bound to a different variable: the instrumentation
// only observes `x = append(x, ...)`, so this append's storage generation is
// not tracked and must be reported as a gap.
func main() {
	x := make([]byte, 2, 2)
	y := append(x, 1)
	fmt.Println(len(y))
}
