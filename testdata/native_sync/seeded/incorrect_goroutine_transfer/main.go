package main

// The buffer is released, then handed to a goroutine.

func main() {
	data := make([]byte, 64)
	keep := data
	done := make(chan struct{})

	data = nil // release
	go func(b []byte) {
		_ = b[0]
		close(done)
	}(keep)
	<-done
}
