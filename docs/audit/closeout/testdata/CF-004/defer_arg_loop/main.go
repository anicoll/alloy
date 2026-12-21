package main

import (
	"fmt"
	"runtime"
)

var sink int

func read(b []byte) { sink += int(b[0]) }

// A per-iteration buffer handed to a deferred call (argument form, no closure
// capture) in a goroutine that ends in runtime.Goexit. Reuse or release at the
// iteration end would be wrong: the deferred read runs after the loop is gone.
func work(n int, done chan<- struct{}) {
	defer close(done)
	for i := 0; i < n; i++ {
		buf := make([]byte, 64)
		buf[0] = byte(i)
		defer read(buf)
	}
	runtime.Goexit()
}

func main() {
	done := make(chan struct{})
	go work(3, done)
	<-done
	fmt.Println("ok")
}
