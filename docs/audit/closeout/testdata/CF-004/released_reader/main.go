package main

import (
	"fmt"
	"runtime"
)

var sink int

// Same goroutine, no concurrency: a deferred reader of a local allocation
// runs after the function body, including on Goexit.
func work() {
	buf := make([]byte, 64)
	buf[0] = 7
	defer func() { sink += int(buf[0]) }()
	runtime.Goexit()
}

func main() {
	done := make(chan struct{})
	go func() { defer close(done); work() }()
	<-done
	fmt.Println(sink)
}
