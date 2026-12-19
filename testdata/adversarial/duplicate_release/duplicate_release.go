package main

// Fixture 6: Duplicate release
// The same buffer is released twice.

var buf []byte

func allocate() {
	buf = make([]byte, 128)
}

func use() {
	if len(buf) > 0 {
		_ = buf[0]
	}
}

func release() {
	// This will be the second release, triggering a duplicate release violation
	buf = nil
}

func main() {
	allocate()
	use()
	release()
	// Try to release again (this should trigger a duplicate release)
	release()
}
