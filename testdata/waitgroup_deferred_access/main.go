package main

import (
	"fmt"
	"sync"
)

// consume defers the access itself: the read runs on the deferred path after
// the completion signal, so Wait can return and the parent may release while
// the child is still accessing p. The defer-stack order is not modelled, so
// the join proof fails closed.
func consume(p []byte, wg *sync.WaitGroup) {
	defer func() {
		v := p[0]
		if v == 99 {
			println(v)
		}
	}()
	defer wg.Done()
}

func launch(n int) {
	data := make([]byte, n)
	var wg sync.WaitGroup
	wg.Add(1)
	go consume(data, &wg)
	wg.Wait()
	println(data[0])
}

func main() {
	launch(4)
	fmt.Println("done")
}