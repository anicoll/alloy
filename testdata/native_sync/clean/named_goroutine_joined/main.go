package main

// Positive control for a named goroutine call: the child owns the transferred
// buffer, the parent never touches it again and joins before exit.

func consume(b []byte, fin chan struct{}) {
	_ = b[0]
	close(fin)
}

func main() {
	data := make([]byte, 64)
	fin := make(chan struct{})
	go consume(data, fin)
	<-fin
}
