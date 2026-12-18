package main

import "fmt"

func build(n int) []byte {
	b := make([]byte, n)
	b[0] = 7
	b[1] = 8
	return b
}

// Both exits read the slice and may release after their own last load,
// before their (potentially blocking) send.
func consume(p []byte, alt bool, out chan<- byte) {
	if alt {
		v := p[0]
		out <- v
		return
	}
	v := p[1]
	out <- v
}

func launch(alt bool, out chan<- byte) {
	b := build(2)
	go consume(b, alt, out)
}

func main() {
	out := make(chan byte, 2)
	launch(false, out)
	launch(true, out)
	fmt.Println(<-out, <-out) // 8 then 7, in completion order
}
