// Command args_two lends one buffer to two joined goroutines that take it as
// an argument.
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
	go func(p []byte, wg *sync.WaitGroup) {
		defer wg.Done()
		analyse(p)
	}(data, &wg)
	go func(p []byte, wg *sync.WaitGroup) {
		defer wg.Done()
		checksum(p)
	}(data, &wg)
	wg.Wait()
}

func main() {
	Owner(8)
	println(total[0], total[1])
}
