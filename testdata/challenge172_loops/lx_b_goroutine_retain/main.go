// lx_b_goroutine_retain: each goroutine reads its buffer only after the gate
// opens, which is after the last round.
package main

import (
	"fmt"
	"sync"
)

func sum(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func main() {
	sizes := []int{6, 5, 6}
	gate := make(chan bool)
	res := make([]int, len(sizes))
	var wg sync.WaitGroup
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte(10*i))
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-gate
			res[i] = sum(b)
		}()
	}
	close(gate)
	wg.Wait()
	fmt.Println(res)
}
