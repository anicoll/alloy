package main

import "fmt"

func build(n int) []byte {
	b := make([]byte, n)
	b[0] = 7
	return b
}

// Mutant: the slice is boxed into an interface for the send. Boxing
// is an escape (and would need a shared-lifetime strategy), so no
// release in consume is sound.
func launch(n int, out chan<- any) {
	b := build(n)
	go consume(b, out)
}

func consume(p []byte, out chan<- any) {
	out <- any(p)
}

func main() {
	out := make(chan any)
	launch(4, out)
	fmt.Println((<-out).([]byte)[0])
}
