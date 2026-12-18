package main

import "fmt"

func build(n int) []byte {
	b := make([]byte, n)
	b[0] = 7
	return b
}

func grand(p []byte, out chan<- byte) {
	v := p[0]
	out <- v
}

// Pure chain with no join: launch -> consume -> grand, each the sole
// remaining owner in turn. Release belongs in grand.
func consume(p []byte, out chan<- byte) {
	go grand(p, out)
}

func launch(out chan<- byte) {
	go consume(build(4), out)
}

func main() {
	out := make(chan byte)
	launch(out)
	fmt.Println(<-out)
}
