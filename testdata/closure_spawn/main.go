package main

import "fmt"

func build(n int) []byte {
	b := make([]byte, n)
	b[0] = 7
	return b
}

// The slice is captured by the spawned closure's environment (copied
// header). With no other parent alias, the closure is the terminal
// owner and may release after its scalar load.
func launch(n int, out chan<- byte) {
	b := build(n)
	go func() {
		out <- b[0]
	}()
}

func main() {
	out := make(chan byte)
	launch(4, out)
	fmt.Println(<-out)
}
