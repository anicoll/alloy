package main

// Channel close as the completion signal.

func main() {
	data := make([]byte, 64)
	done := make(chan struct{})

	go func() {
		_ = data[0]
		close(done)
	}()

	<-done
	_ = data[0]
}
