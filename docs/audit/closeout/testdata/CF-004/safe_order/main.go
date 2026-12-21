package main

import (
	"fmt"
	"runtime"
	"sync"
)

var sink int

// Positive control: the signal is registered first, so it runs last, after the reader.
func main() {
	buf := make([]byte, 64)
	buf[0] = 7
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer func() { sink += int(buf[0]) }()
		runtime.Goexit()
	}()
	wg.Wait()
	fmt.Println(sink)
}
