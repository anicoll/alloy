package main

import "sync"

var sink int

func work(p []byte, wg *sync.WaitGroup, quick bool) {
	if quick {
		wg.Done()
		return
	}
	for i := 0; i < 5000000; i++ {
		sink += int(p[i%len(p)])
	}
}

func main() {
	buf := make([]byte, 32)
	var wg sync.WaitGroup
	wg.Add(1)
	go work(buf, &wg, false)
	go work(nil, &wg, true)
	wg.Wait()
}
