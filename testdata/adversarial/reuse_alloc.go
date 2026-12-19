package main

// Fixture 9: Reused allocation identity
// A buffer is allocated, released, and then the same memory is reused for a new allocation.

var buf []byte

func allocate1() {
	buf = make([]byte, 128)
}

func access1() {
	if len(buf) > 0 {
		_ = buf[0]
	}
}

func release() {
	buf = nil
}

func allocate2() {
	// This allocates new storage that may reuse the same memory
	buf = make([]byte, 128)
}

func access2() {
	if len(buf) > 0 {
		_ = buf[0]
	}
}

func main() {
	allocate1()
	access1()
	release()
	allocate2()
	access2()
}
