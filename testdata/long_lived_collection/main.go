package main

import "fmt"

// A fixed process-lifetime collection retaining allocations in
// package-level slots.
var retained [4][]byte
var retainedCount int

func retain(n int) {
	b := make([]byte, n)
	b[0] = 7
	retained[retainedCount] = b
	retainedCount++
}

func main() {
	retain(4)
	fmt.Println(retained[0][0])
}
