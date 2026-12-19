package main

import "sync"

func build(n int) []byte {
	b := make([]byte, n)
	b[0] = 7
	return b
}

func reader(p []byte, wg *sync.WaitGroup) {
	v := p[0]
	_ = v
	wg.Done()
}

// Fully modelled by both the lifetime checker (joined borrowing) and
// the independent SSA frontend (straight-line Add/spawn/Done/Wait):
// the site should be reported model_checked.
func launch() {
	b := build(4)
	var wg sync.WaitGroup
	wg.Add(1)
	go reader(b, &wg)
	wg.Wait()
	_ = b[0]
}

func main() {
	launch()
}
