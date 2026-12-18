package main

import "fmt"

func build(n int) []byte {
	b := make([]byte, n)
	b[0] = 7
	return b
}

func consume(p []byte, out chan<- byte) {
	v := p[0]
	out <- v
}

// Mutant: the same instance is both spawned to consume AND returned
// to the caller, who reads it afterwards. Ownership forks; a release
// in consume would race the caller's read.
func launchFork(n int, out chan<- byte) []byte {
	b := build(n)
	go consume(b, out)
	return b
}

func main() {
	out := make(chan byte)
	b := launchFork(4, out)
	fmt.Println(<-out, b[0])
}
