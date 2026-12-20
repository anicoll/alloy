package main

import "fmt"

func show(b []byte, out chan<- string, gate <-chan struct{}) {
	<-gate // runs after the producing iteration has ended
	out <- string(b)
}

func main() {
	out := make(chan string, 3)
	gate := make(chan struct{})
	for i := 0; i < 3; i++ {
		buf := make([]byte, 3)
		buf[0], buf[1], buf[2] = 'a'+byte(i), 'a'+byte(i), 'a'+byte(i)
		go show(buf, out, gate)
	}
	close(gate)
	fmt.Println(<-out, <-out, <-out)
}
