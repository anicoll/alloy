package main

// Fixture 1: Release before final slice read
// The buffer is released at the end of allocate(), but then accessed in read().

var buf []byte

func allocate() {
	buf = make([]byte, 128)
	// Release happens at end of function via transformer
}

func read() {
	// This should be detected as a violation: access after release
	if len(buf) > 0 {
		_ = buf[0]
	}
}

func main() {
	allocate()
	read()
}
