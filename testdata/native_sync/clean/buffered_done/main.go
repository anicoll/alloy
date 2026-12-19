package main

// Buffered completion signal (capacity 1).

func main() {
	data := make([]byte, 64)
	done := make(chan struct{}, 1)

	go func() {
		_ = data[0]
		done <- struct{}{}
	}()

	<-done
	_ = data[0]
}
