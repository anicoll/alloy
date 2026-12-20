package main

import "fmt"

func work(buf []byte, out chan<- int) {
	buf[0] = 1
	out <- int(buf[0])
}

func main() {
	a := make([]byte, 64)
	b := make([]byte, 64)
	c := make([]byte, 64)
	res := make(chan int)
	go work(a, res)
	go work(b, res)
	go work(c, res)
	t := 0
	for i := 0; i < 3; i++ {
		t += <-res
	}
	a = nil
	b = nil
	c = nil
	fmt.Println(t)
}
