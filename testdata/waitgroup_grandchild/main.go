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

func grand(p []byte) {
	if p[0] == 99 {
		println(p[0])
	}
}

// Mutant: the child spawns a grandchild holding p and signals Done
// immediately. Wait does not join the grandchild, so the parent's
// post-Wait release would race it.
func reader(p []byte, wg *sync.WaitGroup) {
	go grand(p)
	wg.Done()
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
