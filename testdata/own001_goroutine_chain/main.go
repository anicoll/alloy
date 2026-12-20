package main

import "fmt"

func helper(b []byte) byte { return b[0] }

func consume(b []byte, out chan<- byte) {
	b[1] = 3
	out <- helper(b)
}

func launch(out chan<- byte) {
	b := make([]byte, 8)
	b[0] = 7
	go consume(b, out)
}

func main() {
	out := make(chan byte)
	launch(out)
	fmt.Println(<-out)
}
