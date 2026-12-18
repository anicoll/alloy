package main

import "fmt"

var sink []byte

func build(n int) []byte {
	b := make([]byte, n)
	b[0] = 7
	return b
}

// Mutant: one path publishes the allocation to a global. Its lifetime
// is no longer bounded by this function.
func launch(n int) {
	sink = build(n)
}

func main() {
	launch(4)
	fmt.Println(sink[0])
}
