package main

import (
	"fmt"
	"sync"
)

var total int
var mu sync.Mutex

// A goroutine started in iteration i reads the buffer after the iteration
// ended, so one reused buffer would be overwritten under it.
func process(messages [][]byte) {
	var wg sync.WaitGroup
	for _, message := range messages {
		buffer := make([]byte, len(message))

		copy(buffer, message)
		wg.Add(1)
		go func() {
			defer wg.Done()
			s := 0
			for _, c := range buffer {
				s += int(c)
			}
			mu.Lock()
			total += s
			mu.Unlock()
		}()
		total += 0
	}
	wg.Wait()
}

func main() {
	process([][]byte{[]byte("hello"), []byte("world!!"), []byte("x")})
	fmt.Println(total)
}
