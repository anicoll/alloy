package main

func work(c chan int) { c <- 1 }

func main() {
	c := make(chan int, 1)
	go work(c)
	select {
	case <-c:
	}
}
