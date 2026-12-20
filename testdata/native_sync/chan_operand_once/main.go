package main

import "fmt"

// A channel operand with side effects must be evaluated exactly once per
// statement (REPRO CC-009): send, receive and close each call pick once.
var calls int
var c = make(chan int, 1)

func pick() chan int {
	calls++
	return c
}

func main() {
	pick() <- 1
	v := <-pick()
	close(pick())
	fmt.Printf("calls=%d v=%d\n", calls, v)
}
