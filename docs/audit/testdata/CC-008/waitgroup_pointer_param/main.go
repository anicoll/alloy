package main

import "sync"

func worker(buf []byte, wg *sync.WaitGroup) {
	defer wg.Done()
	_ = buf[0]
}

// The Done goes through a *WaitGroup parameter. The shadow runtime keys the
// synchronization object on &wg (the address of the parameter variable), not
// on the WaitGroup it points to, so Wait never sees the Done.
func main() {
	data := make([]byte, 64)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { worker(data, &wg) }()
	wg.Wait()
	data = nil
}
