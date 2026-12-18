package main

import "fmt"

func build(n int) []byte {
	b := make([]byte, n)
	b[0] = 7
	return b
}

// Mutant: the parent reads b after spawning. The child can finish (and
// release) first, so a child-only release is unsound.
func launch(n int, out chan<- byte) {
	b := build(n)
	go consume(b, out)
	println(b[0])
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
