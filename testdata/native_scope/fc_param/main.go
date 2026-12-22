package main

import "time"

func use(b []byte, ch chan int) {
	switch {
	default:
		var b []byte
		_ = b
	}
	go func() {
		_ = b[0]
		ch <- 1
	}()
	time.Sleep(100 * time.Millisecond)
}

func main() {
	data := make([]byte, 4)
	use(data, make(chan int, 1))
}
