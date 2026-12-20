package main

import "sync"

var sink int

func scan(p []byte, wg *sync.WaitGroup) {
	for i := 0; i < 5000000; i++ {
		sink += int(p[i%len(p)])
	}
	// forgets wg.Done
}

func main() {
	buf := make([]byte, 128)
	var wg sync.WaitGroup
	wg.Add(1)
	go scan(buf, &wg)
	wg.Done()
	wg.Wait()
}
