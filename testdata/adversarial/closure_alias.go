package main

// Fixture 7: Captured closure alias
// A closure captures a buffer, and the buffer is released while the closure still exists.

func main() {
	buf := make([]byte, 128)
	
	closure := func() {
		// This access happens after the buffer is released
		if len(buf) > 0 {
			_ = buf[0]
		}
	}
	
	// Release the buffer
	buf = nil
	
	// But the closure still exists and can be called
	closure()
}
