package main

// A receive used as an expression (here the condition of an if) is not
// instrumented as an acquire.
func main() {
	data := make([]byte, 64)
	keep := data
	done := make(chan bool)
	go func() {
		_ = keep[0]
		done <- true
	}()
	if <-done {
		data = nil
	}
}
