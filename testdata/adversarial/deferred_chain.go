package main

// Fixture 8: Deferred access
// A deferred function accesses a buffer after it has been released.

var buf []byte

func allocate() {
	buf = make([]byte, 128)
}

func process() {
	if len(buf) > 0 {
		_ = buf[0]
	}
}

func main() {
	allocate()
	
	// Defer a function that will access the buffer
	defer func() {
		if len(buf) > 0 {
			_ = buf[0]
		}
	}()
	
	process()
	
	// Release the buffer
	buf = nil
	
	// The deferred function will run after this, accessing the released buffer
}
