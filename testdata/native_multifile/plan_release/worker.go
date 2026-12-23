package main

func worker(p []byte, done chan int) {
	p[0]++
	done <- 1
}
