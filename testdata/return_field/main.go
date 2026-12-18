package main

import "fmt"

type box struct{ B []byte }

func unbox(x box) []byte { return x.B }

func build(n int) []byte {
	b := make([]byte, n)
	b[0] = 7
	return b
}

// Mutant: freshness is lost through a struct field. The allocation is
// stored into a box (an untracked heap address in v1) and later
// loaded back out, so no unique-owner release is proved.
func launch(out chan<- byte) {
	bx := box{B: build(4)}
	go consume(unbox(bx), out)
}

func consume(p []byte, out chan<- byte) {
	v := p[0]
	out <- v
}

func main() {
	out := make(chan byte)
	launch(out)
	fmt.Println(<-out)
}
