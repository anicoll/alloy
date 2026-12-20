package main

import "sync"

// The child signals only when early is false: on the early path it returns
// without Done, so Wait is only ever released by a Done that is not its own.
func reader(p []byte, wg *sync.WaitGroup, early bool) {
	if early {
		return
	}
	for i := 0; i < 1000; i++ {
		_ = p[i%len(p)]
	}
	wg.Done()
}

func main() {
	b := make([]byte, 64)
	var wg sync.WaitGroup
	wg.Add(1)
	go reader(b, &wg, false)
	wg.Wait()
	_ = b[0]
}
