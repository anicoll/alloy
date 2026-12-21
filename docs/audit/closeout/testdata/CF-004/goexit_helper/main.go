package main

import (
	"fmt"
	"runtime"
	"sync"
)

var sink int

func bail() { runtime.Goexit() }

// Goexit in a helper skips the straight-line read after it; the deferred
// reader is the only access that runs, and it is ordered before Done.
func main() {
	buf := make([]byte, 64)
	buf[0] = 7
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer func() { sink += int(buf[0]) }()
		bail()
		sink += int(buf[1])
	}()
	wg.Wait()
	fmt.Println(sink)
}
