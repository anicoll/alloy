package main

// A buffered channel carries an unrelated message. Receiving it says nothing
// about the child's later read, so releasing after it is premature.

func main() {
	data := make([]byte, 64)
	keep := data
	unrelated := make(chan struct{}, 1)
	gate := make(chan struct{})
	fin := make(chan struct{})

	go func() {
		unrelated <- struct{}{}
		<-gate
		_ = keep[0]
		close(fin)
	}()

	<-unrelated
	data = nil // release after an unrelated receive
	close(gate)
	<-fin
}
