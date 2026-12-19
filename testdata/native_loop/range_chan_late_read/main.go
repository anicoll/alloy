package main

// The producer closes the channel (ending the consumer's range) and only
// then reads the buffer the consumer is about to release.

func main() {
	data := make([]byte, 64)
	keep := data
	ch := make(chan int)
	gate := make(chan struct{})
	fin := make(chan struct{})

	go func() {
		ch <- 1
		close(ch)
		<-gate
		_ = keep[0] // after the range ended and the release happened
		close(fin)
	}()

	for range ch {
	}
	data = nil // release; the producer still reads afterwards
	close(gate)
	<-fin
}
