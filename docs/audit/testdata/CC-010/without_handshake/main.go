package main

import "sync"

func reader(p []byte, wg *sync.WaitGroup) {
	_ = p[0]
	_ = p[1]
}

func main() {
	b := make([]byte, 64)
	var wg sync.WaitGroup
	wg.Add(1)
	go reader(b, &wg)
	wg.Done() // parent signals on behalf of the child
	wg.Wait()
	_ = b[0]
}
