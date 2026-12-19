package main

// Scalar channel signals completion BEFORE the child's final access, and the
// parent releases right after the signal.

func main() {
	data := make([]byte, 64)
	keep := data
	done := make(chan struct{})
	gate := make(chan struct{})
	fin := make(chan struct{})

	go func() {
		done <- struct{}{}
		<-gate
		_ = keep[0]
		close(fin)
	}()

	<-done
	data = nil // release after the early signal
	close(gate)
	<-fin
}
