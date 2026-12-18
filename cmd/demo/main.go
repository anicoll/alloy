// Command demo is the worked example for golife: an allocation created
// by build, transferred to a goroutine by launch, and consumed (scalar
// load, then scalar send) by consume. It runs under stock Go unchanged.
package main

import "fmt"

func build(n int) []byte {
	b := make([]byte, n)
	b[0] = 7
	return b
}

func launch(n int, out chan<- byte) {
	b := build(n)
	go consume(b, out)
}

func consume(p []byte, out chan<- byte) {
	v := p[0]
	out <- v
}

func main() {
	out := make(chan byte)
	launch(4, out)
	fmt.Println(<-out)
}
