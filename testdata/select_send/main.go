package main

import "fmt"

func build(n int) []byte {
	b := make([]byte, n)
	b[0] = 7
	return b
}

func launch(n int, out chan<- []byte, cancel <-chan struct{}) {
	b := build(n)
	go consume(b, out, cancel)
}

// Mutant (v1): the send participates in a select. Transfer only
// happens on the chosen arm; losing-arm evaluation and cancellation
// paths are not modelled yet.
func consume(p []byte, out chan<- []byte, cancel <-chan struct{}) {
	select {
	case out <- p[:1]:
	case <-cancel:
	}
}

func main() {
	out := make(chan []byte)
	cancel := make(chan struct{})
	launch(4, out, cancel)
	fmt.Println((<-out)[0])
}
