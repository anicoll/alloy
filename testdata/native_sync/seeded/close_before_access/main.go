package main

// Channel close signals completion BEFORE the child's final access; the
// parent releases right after the close and the access follows the release.

func main() {
	data := make([]byte, 64)
	keep := data
	done := make(chan struct{})
	gate := make(chan struct{})
	fin := make(chan struct{})

	go func() {
		close(done)
		<-gate
		_ = keep[0]
		close(fin)
	}()

	<-done
	data = nil // release after the early close
	close(gate)
	<-fin
}
