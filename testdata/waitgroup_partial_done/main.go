package main

import "sync"

func reader(p []byte, wg *sync.WaitGroup, early bool) {
	if early {
		wg.Done()
		return
	}
	for i := 0; i < 1000000; i++ {
		_ = p[i%len(p)]
	}
}

func main() {
	b := make([]byte, 64)
	var wg sync.WaitGroup
	wg.Add(1)
	go reader(b, &wg, false) // reads b, never signals
	go reader(nil, &wg, true) // signals for the group immediately
	wg.Wait()
	_ = b[0]
}
