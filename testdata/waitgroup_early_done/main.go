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

// Mutant: Done is signalled before the read. Wait can return while
// the child still accesses p, so the parent's post-Wait read defeats
// a child/parent release proof.
func reader(p []byte, wg *sync.WaitGroup) {
	wg.Done()
	v := p[0]
	if v == 99 {
		println(v)
	}
}

func launchJoined(out chan<- byte) {
	b := build(4)
	var wg sync.WaitGroup
	wg.Add(1)
	go reader(b, &wg)
	wg.Wait()
	out <- b[0]
}

func main() {
	out := make(chan byte, 1)
	launchJoined(out)
	fmt.Println(<-out)
}
