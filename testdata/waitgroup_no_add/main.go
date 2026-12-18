package main

import (
	"fmt"
	"sync"
)

func build(n int) []byte {
	b := make([]byte, n)
	b[0] = 7
	return b
}

func reader(p []byte, wg *sync.WaitGroup) {
	v := p[0]
	if v == 99 {
		println(v)
	}
	wg.Done()
}

// Mutant (analysis only; at runtime Done without Add panics):
// Wait with counter zero returns immediately, so it joins nothing.
// The parent's post-Wait read is unprotected.
func launchJoined(out chan<- byte) {
	b := build(4)
	var wg sync.WaitGroup
	go reader(b, &wg)
	wg.Wait()
	out <- b[0]
}

func main() {
	out := make(chan byte, 1)
	launchJoined(out)
	fmt.Println(<-out)
}
