// Command issue holds the bounded shared borrowing example of issue #128
// section 3 as the issue writes it: process borrows data from its caller and
// two goroutines capture it before Wait.
package main

import "sync"

var total [2]int

func analyse(p []byte)  { total[0] += int(p[0]) }
func checksum(p []byte) { total[1] += int(p[0]) }

func process(data []byte) {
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

func Owner(n int) {
	data := make([]byte, n)
	data[0] = 1
	process(data)
}

func main() {
	Owner(8)
	println(total[0], total[1])
}
