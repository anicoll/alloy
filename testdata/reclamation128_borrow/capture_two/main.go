// Command capture_two allocates the buffer in the function that lends it to
// two capturing goroutines and joins them.
package main

import "sync"

var total [2]int

func analyse(p []byte)  { total[0] += int(p[0]) }
func checksum(p []byte) { total[1] += int(p[0]) }

func Owner(n int) {
	data := make([]byte, n)
	data[0] = 1
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		analyse(data)
	}()
	go func() {
		defer wg.Done()
		checksum(data)
	}()
	wg.Wait()
}

func main() {
	Owner(8)
	println(total[0], total[1])
}
