package main

import "fmt"

func build(n int) []byte {
	b := make([]byte, n)
	b[0] = 7
	return b
}

func launch(n int, out chan<- []byte) {
	b := build(n)
	go consume(b, out)
}

func consume(p []byte, out chan<- []byte) {
	out <- p[:1]
}

// Mutant (v1): a buffered channel. Per-item obligations, abandonment
// and queue destruction are not modelled yet, so this stays unknown
// even though this execution is benign.
func main() {
	out := make(chan []byte, 1)
	launch(4, out)
	fmt.Println((<-out)[0])
}
