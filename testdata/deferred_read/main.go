package main

import "fmt"

func build(n int) []byte {
	b := make([]byte, n)
	b[0] = 7
	return b
}

// Mutant: a deferred closure reads p during return/panic unwinding.
// A release after the first load would precede that deferred access.
func launch(n int, out chan<- byte) {
	b := build(n)
	go consume(b, out)
}

func consume(p []byte, out chan<- byte) {
	defer func() { println(p[0]) }()
	v := p[0]
	out <- v
}

func main() {
	out := make(chan byte)
	launch(4, out)
	fmt.Println(<-out)
}
