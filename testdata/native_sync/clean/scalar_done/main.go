package main

// Scalar channel carries no heap payload but orders the child's read before
// the parent's final read and release.

func main() {
	data := make([]byte, 64)
	done := make(chan struct{})

	go func() {
		_ = data[0]
		done <- struct{}{}
	}()

	<-done
	_ = data[0]
}
