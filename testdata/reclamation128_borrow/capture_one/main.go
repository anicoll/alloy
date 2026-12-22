// Command capture_one lends one buffer to a single joined goroutine that
// captures it.
package main

import "sync"

var total int

func Owner(n int) {
	data := make([]byte, n)
	data[0] = 1
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		total += int(data[0])
	}()
	wg.Wait()
}

func main() {
	Owner(8)
	println(total)
}
