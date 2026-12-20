package main

import "fmt"

var calls int
var chans = []chan int{make(chan int, 4), make(chan int, 4)}

// pick has a side effect: it returns a different channel on every call.
func pick() chan int {
	calls++
	return chans[calls%2]
}

func main() {
	data := make([]byte, 8)
	_ = data[0]
	chans[1] <- 7
	v := <-pick()
	fmt.Println("received", v, "pick calls", calls)
}
