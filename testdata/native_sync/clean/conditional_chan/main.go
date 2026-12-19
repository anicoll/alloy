package main

// A conditional channel receive that does execute before the release.

func main() {
	data := make([]byte, 64)
	done := make(chan struct{})
	wait := len(data) > 0

	go func() {
		_ = data[0]
		done <- struct{}{}
	}()

	if wait {
		<-done
	}
	_ = data[0]
}
