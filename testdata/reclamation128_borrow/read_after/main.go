// Command read_after is the recognised join, with a read by the owner after
// Wait.
package main

import "sync"

var total int

func Owner(n int) {
	data := make([]byte, n)
	data[0] = 1
	var wg sync.WaitGroup
	wg.Add(1)
	go func(p []byte, wg *sync.WaitGroup) {
		defer wg.Done()
		total += int(p[0])
	}(data, &wg)
	wg.Wait()
	total += int(data[0])
}

func main() {
	Owner(8)
	println(total)
}
