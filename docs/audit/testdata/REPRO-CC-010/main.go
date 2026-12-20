package main

import "sync"

func helper(ch chan []byte) {
	x := <-ch
	_ = x[0]
}

func reader(p []byte, wg *sync.WaitGroup) {
	_ = p[0]
	_ = p[1]
}

func main() {
	tok := make([]byte, 1)
	ch := make(chan []byte, 1) // unbuffered handshake before the real work
	go helper(ch)
	ch <- tok

	b := make([]byte, 64)
	var wg sync.WaitGroup
	wg.Add(1)
	go reader(b, &wg)
	wg.Done() // parent signals for the child: Wait returns while reader may still read b
	wg.Wait()
	_ = b[0]
}
