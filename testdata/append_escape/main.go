package main

import "fmt"

func build(n int) []byte {
	b := make([]byte, n)
	b[0] = 7
	return b
}

// Mutant: append may reuse the backing store or allocate a new one;
// the tracked site's identity is no longer stable across the append.
func launch(n int, out chan<- byte) {
	b := append(build(n), 9)
	go consume(b, out)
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
