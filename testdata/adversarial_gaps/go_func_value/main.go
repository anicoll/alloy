package main

// A go statement on a function value is declined: the callee is not a
// top-level function the instrumentation can resolve.
func main() {
	c := make(chan int, 1)
	send := func(c chan int) { c <- 1 }
	go send(c)
	<-c
}
