package main

type worker struct{}

func (worker) run(c chan int) { c <- 1 }

// A go statement on a method is declined: the receiver would have to be
// evaluated at the spawn, and that is not modelled.
func main() {
	c := make(chan int, 1)
	var w worker
	go w.run(c)
	<-c
}
