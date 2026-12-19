package main

// The completion receive is conditional and the condition is false, so the
// parent releases with no ordering after the child's read.

func main() {
	data := make([]byte, 64)
	keep := data
	done := make(chan struct{})
	gate := make(chan struct{})
	fin := make(chan struct{})
	wait := len(data) == 0 // false: the receive below is skipped

	go func() {
		<-gate
		_ = keep[0]
		done <- struct{}{}
		close(fin)
	}()

	if wait {
		<-done
	}
	data = nil // release without waiting for the child
	close(gate)
	<-done
	<-fin
}
