package main

import "sync"

func main() {
	b := newBuffer()
	b[0] = 7
	done := make(chan int, 1)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		produce(b, done)
	}()
	consume(done)
	wg.Wait()
	b[0]++
	exit(0)
}
