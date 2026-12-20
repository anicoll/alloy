package main

import "sync"

func reader(p []byte, wg *sync.WaitGroup) {
	for i := 0; i < 1000000; i++ {
		_ = p[i%len(p)]
	}
}

func main() {
	b := make([]byte, 64)
	var wg sync.WaitGroup
	wg.Add(1)
	go reader(b, &wg)
	wg.Done() // parent signals on behalf of child
	wg.Wait()
}
