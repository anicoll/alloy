package main

import (
	"fmt"
	"runtime"
	"sync"
)

var sink int

// The child registers the reader FIRST (runs last) and the join signal SECOND
// (runs first). runtime.Goexit runs both defers; wg.Done fires before the
// reader touches buf, so the parent's Wait returns while the read is pending.
func main() {
	buf := make([]byte, 64)
	buf[0] = 7
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer func() { sink += int(buf[0]) }() // deferred reader, runs after Done
		defer wg.Done()
		runtime.Goexit()
	}()
	wg.Wait()
	// a release of buf is proposed here (after the join): the deferred read is still pending
	fmt.Println(sink >= 0)
}
