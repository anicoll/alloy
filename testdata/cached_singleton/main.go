package main

import "fmt"

var cached []byte

// Mutant: the "fresh" allocation is cached and shared. Returning a
// pointer says nothing about freshness; the store to the global and
// the later load both defeat a unique-owner release.
func get(n int) []byte {
	if cached == nil {
		b := make([]byte, n)
		b[0] = 7
		cached = b
	}
	return cached
}

func launch(n int, out chan<- byte) {
	go consume(get(n), out)
}

func consume(p []byte, out chan<- byte) {
	v := p[0]
	out <- v
}

func main() {
	out := make(chan byte)
	launch(4, out)
	fmt.Println(<-out)
}
