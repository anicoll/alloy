package main

import "fmt"

func main() {
	ch := make(chan []byte, 2)
	done := make(chan struct{})
	go func() {
		for b := range ch {
			_ = b[0]
		}
		close(done)
	}()
	for i := 0; i < 5; i++ {
		buf := make([]byte, 16)
		buf[0] = byte(i)
		ch <- buf
	}
	close(ch)
	<-done
	fmt.Println("ok")
}
