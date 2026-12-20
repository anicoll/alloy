package main

import (
	"fmt"
	"sync"
)

func main() {
	a := make([]byte, 64)
	ka := a
	ch := make(chan int, 2)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_ = ka[0]
		ch <- 1
	}()
	go func() {
		defer wg.Done()
		ch <- 2
	}()
	// wait without HB to ch: poll len
	for len(ch) < 2 {
	}
	v := <-ch
	a = nil
	fmt.Println("got", v)
	wg.Wait()
}
