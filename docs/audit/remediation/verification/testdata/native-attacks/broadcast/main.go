package main

import "sync"

func main() {
	a := make([]byte, 64)
	ka := a
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-stop
			_ = ka[0]
		}()
	}
	close(stop)
	wg.Wait()
	a = nil
}
