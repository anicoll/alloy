package main

import "fmt"

func build(n int) []byte {
	b := make([]byte, n)
	b[0] = 7
	return b
}

// Mutant: the closure captures only a subslice s, but the parent then
// reads the base slice b. Scanning only the captured value s misses
// the surviving parent alias b, which shares the backing store.
func launch(out chan<- byte) {
	b := build(4)
	s := b[:1]
	go func() {
		out <- s[0]
	}()
	println(b[0])
}

func main() {
	out := make(chan byte)
	launch(out)
	fmt.Println(<-out)
}
