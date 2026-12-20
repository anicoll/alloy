package main

// defer close(done) is the idiomatic completion signal; the transform only
// instruments close(...) as an expression statement, not a deferred close.
func main() {
	data := make([]byte, 64)
	keep := data
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = keep[0]
	}()
	<-done
	data = nil
}
