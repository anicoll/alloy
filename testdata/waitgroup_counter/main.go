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

// The issue #9 §1 counterexample: a conditional early Done on one path
// satisfies the checker despite an earlier completion signal existing on
// another path. With early == true the child signals Done BEFORE its
// access; Wait can return and the parent may release while the child is
// still reading (use after free).
func consume(data []byte, wg *sync.WaitGroup, early bool) {
	if early {
		wg.Done()
	}

	println(data[0])

	if !early {
		wg.Done()
	}
}

func launch(n int, early bool) {
	data := make([]byte, n)

	var wg sync.WaitGroup
	wg.Add(1)

	go consume(data, &wg, early)

	wg.Wait()

	println(data[0])
}

func main() {
	launch(4, true)
	fmt.Println("done")
}