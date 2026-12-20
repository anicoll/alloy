package main

import "fmt"

var closes int

func mk() chan int { c := make(chan int, 1); closes++; return c }

func main() {
	c := make(chan int, 1)
	c <- 1
	f := func() chan int { closes++; return c }
	close(f())
	fmt.Println("closes", closes)
}
