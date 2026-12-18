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

// signalDone operates on the WaitGroup passed to it. Its parameter is an
// alias of the joined group — a different SSA value the checker cannot prove
// denotes the same group — so the identity proof fails closed.
func signalDone(wg *sync.WaitGroup) {
	wg.Done()
}

func launch(n int) {
	data := make([]byte, n)
	var wg sync.WaitGroup
	wg.Add(1)
	go consume(data, &wg)
	signalDone(&wg) // a Done on the aliased value, not the joined group
	wg.Wait()
	println(data[0])
}

func main() {
	launch(4)
	fmt.Println("done")
}