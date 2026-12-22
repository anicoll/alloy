package main

import "time"

func main() {
	b := make([]byte, 4)
	in := make(chan []byte, 1)
	in <- b
	go func() {
		b := <-in
		_ = b[0]
	}()
	time.Sleep(100 * time.Millisecond)
}
