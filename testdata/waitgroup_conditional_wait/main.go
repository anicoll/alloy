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

// Mutant: on the !flag path the parent reads without waiting. Wait does
// not dominate every parent access, so the join proof must fail.
func launch(n int, flag bool) {
	data := make([]byte, n)
	var wg sync.WaitGroup
	wg.Add(1)
	go consume(data, &wg)
	if flag {
		wg.Wait()
		println(data[0])
	} else {
		println(data[0])
	}
}

func main() {
	launch(4, true)
	fmt.Println("done")
}