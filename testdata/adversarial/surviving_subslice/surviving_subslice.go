package main

// Fixture 2: Release with surviving subslice
// The buffer is released, but a subslice still references the same storage.

func main() {
	buf := make([]byte, 128)
	sub := buf[:64]
	
	// Release the main buffer
	buf = nil
	
	// But the subslice still exists and can be accessed
	if len(sub) > 0 {
		_ = sub[0]
	}
}
