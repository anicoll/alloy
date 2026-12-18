package main

import "fmt"

func build(n int) []byte {
	b := make([]byte, n)
	b[0] = 7
	return b
}

func worker(jobs <-chan []byte, out chan<- byte) {
	for p := range jobs {
		out <- p[0]
	}
}

// Excluded in v1: a reusable pool over a buffered channel with a
// send loop. Per-item obligations, queue abandonment, worker
// lifetimes and loop-carried sites all need the later proofs.
func main() {
	jobs := make(chan []byte, 2)
	out := make(chan byte, 2)
	for w := 0; w < 2; w++ {
		go worker(jobs, out)
	}
	for i := 0; i < 2; i++ {
		jobs <- build(4)
	}
	close(jobs)
	fmt.Println(<-out, <-out)
}
