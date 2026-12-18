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

func consume(p []byte, wg *sync.WaitGroup) {
	v := p[0]
	if v == 99 {
		println(v)
	}
	wg.Done()
}

// Mutant: an unrelated goroutine signals completion on the same group.
// Its Done can fire before the child reads, so Wait can return while the
// child still accesses p.
func launch(n int) {
	data := make([]byte, n)
	var wg sync.WaitGroup
	wg.Add(1)
	go consume(data, &wg)
	go func() {
		wg.Done() // unrelated completion signal on the same group
	}()
	wg.Wait()
	println(data[0])
}

func main() {
	launch(4)
	fmt.Println("done")
}