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

// Mutant: the WaitGroup value is reused across two generations. Each
// generation borrows a distinct buffer, but the group's counter is re-armed
// by a second Add on the same group value. The checker cannot match the
// group to a single generation, so the join proof fails closed.
func launch(n int) {
	data := make([]byte, n)
	var wg sync.WaitGroup
	wg.Add(1)
	go consume(data, &wg)
	wg.Wait()
	// Second generation on the same group value.
	wg.Add(1)
	data2 := make([]byte, n)
	go consume(data2, &wg)
	wg.Wait()
	println(data2[0])
}

func main() {
	launch(4)
	fmt.Println("done")
}