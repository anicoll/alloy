package main

// Go spec: a receive from an unbuffered channel is synchronized before the
// completion of the corresponding send. The child's read of data therefore
// happens before main's release (child read -> child receive -> main send
// completes -> release). Alloy's instrumentation only joins on send->receive.
func main() {
	data := make([]byte, 64)
	keep := data
	ch := make(chan struct{})
	go func() {
		_ = keep[0]
		<-ch
	}()
	ch <- struct{}{}
	data = nil
}
