package main

import (
	"fmt"
	"sync"
)

// Mutant: two Done instructions on mutually exclusive branches. On the
// mode == 0 path the completion signal fires BEFORE the read, so Wait can
// return and the parent may release while the child is still accessing p.
// The join proof must check every Done's reachable aftermath, not just the
// first clean-looking one.
func consume(p []byte, wg *sync.WaitGroup, mode int) {
	if mode == 0 {
		wg.Done()
		v := p[0]
		if v == 99 {
			println(v)
		}
	} else {
		v := p[0]
		if v == 99 {
			println(v)
		}
		wg.Done()
	}
}

func launch(n int, mode int) {
	data := make([]byte, n)
	var wg sync.WaitGroup
	wg.Add(1)
	go consume(data, &wg, mode)
	wg.Wait()
	println(data[0])
}

func main() {
	launch(4, 0)
	fmt.Println("done")
}