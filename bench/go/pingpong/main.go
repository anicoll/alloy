package main

import "fmt"

func pong(in chan int, out chan int) {
	for v := range in {
		out <- v + 1
	}
}

func main() {
	ping := make(chan int)
	back := make(chan int)
	total := 0
	go pong(ping, back)
	for i := 0; i < 200000; i++ {
		ping <- i
		total += <-back
	}
	close(ping)
	fmt.Println(total)
}
