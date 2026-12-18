package main

import (
	"fmt"
	"sync"
)

func consume(p []byte, wg *sync.WaitGroup) {
	v := p[0]
	if v == 99 {
		println(v)
	}
	wg.Done()
}

// Mutant: the Add delta is a variable, not a constant 1. The checker cannot
// reason about the counter's value across the join, so variable deltas (and
// Add(0)) are not modelled in v1 and the join proof fails closed.
func launch(n int, delta int) {
	data := make([]byte, n)
	var wg sync.WaitGroup
	wg.Add(delta)
	go consume(data, &wg)
	wg.Wait()
	println(data[0])
}

func main() {
	launch(4, 1)
	fmt.Println("done")
}