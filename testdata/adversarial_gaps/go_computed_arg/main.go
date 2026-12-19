package main

func id(c chan int) chan int { return c }

func work(c chan int) { c <- 1 }

// A computed argument is declined: evaluating it in the parent at the spawn
// is not modelled.
func main() {
	c := make(chan int, 1)
	go work(id(c))
	<-c
}
