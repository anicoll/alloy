// lx_r_goroutine_retain: the first buffer is read by a goroutine that waits
// for the end of the loop.
package main

import (
	"fmt"
	"sync"
)

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func sum(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

func main() {
	gate := make(chan bool)
	res := make([]int, 3)
	t := 0
	var wg sync.WaitGroup
	for i := range res {
		a := make([]byte, i+3)
		b := make([]byte, i+2)
		fill(a, byte(10*i))
		fill(b, byte(i))
		t += sum(b)
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-gate
			res[i] = sum(a)
		}()
	}
	close(gate)
	wg.Wait()
	fmt.Println(res, t)
}
