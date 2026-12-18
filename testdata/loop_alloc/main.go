package main

import "fmt"

// Mutant: one static site denotes many dynamic objects, and the same
// parent value may be spawned repeatedly. A per-iteration proof would
// be needed; v1 declines.
func launch(out chan<- byte) {
	for i := 0; i < 2; i++ {
		b := make([]byte, 1)
		b[0] = byte(i)
		go consume(b, out)
	}
}

func consume(p []byte, out chan<- byte) {
	v := p[0]
	out <- v
}

func main() {
	out := make(chan byte, 2)
	launch(out)
	fmt.Println(<-out, <-out)
}
