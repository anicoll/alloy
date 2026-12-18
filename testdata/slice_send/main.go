package main

import "fmt"

func build(n int) []byte {
	b := make([]byte, n)
	b[0] = 7
	return b
}

// Mutant: a subslice header crosses the channel. Even a one-byte view
// keeps the whole backing store alive; releasing before the send (or in
// consume at all) would be premature.
func launch(n int, out chan<- []byte) {
	b := build(n)
	go consume(b, out)
}

func consume(p []byte, out chan<- []byte) {
	out <- p[:1]
}

func main() {
	out := make(chan []byte)
	launch(4, out)
	fmt.Println((<-out)[0])
}
