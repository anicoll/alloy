package main

import "fmt"

func build(n int) []byte {
	b := make([]byte, n)
	b[0] = 7
	return b
}

func rec(b []byte, n int) []byte {
	if n <= 0 {
		return b
	}
	return rec(b, n-1)
}

func launch(out chan<- byte) {
	go consume(rec(build(4), 2), out)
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
