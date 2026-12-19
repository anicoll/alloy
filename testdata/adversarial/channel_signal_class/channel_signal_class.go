package main

// Fixture 5: Scalar channel signal before final access
// A channel signals completion before the final access happens.

var done chan bool
var buf []byte

func worker() {
	buf = make([]byte, 128)
	
	// Signal completion before accessing
	done <- true
	
	// But then access the buffer
	if len(buf) > 0 {
		_ = buf[0]
	}
}

func main() {
	done = make(chan bool)
	
	go worker()
	
	// Receive the signal
	<-done
	
	// Access after receiving signal (but worker may still be running)
	if len(buf) > 0 {
		_ = buf[0]
	}
}
