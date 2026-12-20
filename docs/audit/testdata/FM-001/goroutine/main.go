package main

import (
	"fmt"
	"sync"
)

var sink [8]byte
var mu sync.Mutex

func consume(b []byte, wg *sync.WaitGroup, i int) {
	defer wg.Done()
	mu.Lock()
	sink[i] = b[0]
	mu.Unlock()
}

func main() {
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		buf := make([]byte, 4)
		buf[0] = byte(i + 1)
		wg.Add(1)
		go consume(buf, &wg, i)
	}
	wg.Wait()
	fmt.Println(sink)
}
