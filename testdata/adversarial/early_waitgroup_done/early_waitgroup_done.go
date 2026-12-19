package main

import (
	"runtime"
	"sync"
	"sync/atomic"
)

// Fixture 4: Early WaitGroup completion
// The WaitGroup is marked as done before the goroutine finishes accessing the
// buffer, so the release at the end of main is not ordered after that access.
//
// The access is forced to run before the program exits: the goroutine sets an
// atomic flag after it, and main spins on the flag before returning. Atomics
// are not a synchronization edge the shadow models, so this guarantees the
// access happens in real time without ordering it for the checker. The
// unsynchronised variant is kept in early_waitgroup_done_unsync.

var buf []byte
var accessed int32

func main() {
	buf = make([]byte, 128)

	var wg sync.WaitGroup
	wg.Add(1)

	go func() {
		// Signal completion before accessing the buffer
		wg.Done()

		// But then access the buffer after signaling
		if len(buf) > 0 {
			_ = buf[0]
		}
		atomic.StoreInt32(&accessed, 1)
	}()

	wg.Wait()

	// Access after WaitGroup completion
	if len(buf) > 0 {
		_ = buf[0]
	}

	// Let the goroutine's access happen before main (and its release) ends.
	for atomic.LoadInt32(&accessed) == 0 {
		runtime.Gosched()
	}
}
