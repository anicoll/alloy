package main

// Cancelled work that is abandoned, not joined: the worker is told to stop
// but still reads the buffer after the parent has released it.

func main() {
	data := make([]byte, 64)
	keep := data
	cancel := make(chan struct{})
	gate := make(chan struct{})
	fin := make(chan struct{})

	go func() {
		<-gate
		_ = keep[0] // still touches the buffer after cancellation
		close(fin)
	}()

	close(cancel) // cancellation is requested, nothing waits for the worker
	data = nil    // release; the worker is abandoned
	close(gate)
	<-fin
}
