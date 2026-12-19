package main

import (
	"time"
)

var globalBuf []byte

func allocate() {
	globalBuf = make([]byte, 128)
	globalBuf[0] = 42
}

func main() {
	allocate()
	
	// Release the buffer by setting it to nil
	globalBuf = nil
	
	time.Sleep(10 * time.Millisecond)
	
	// This should trigger a use-after-free violation
	if globalBuf != nil {
		_ = globalBuf[0]
	}
}