// lx_g_goroutine_retain: the readers start after the last round.
package main

import (
	"fmt"
	"sync"
)

func main() {
	gate := make(chan struct{})
	out := make([]string, 3)
	var wg sync.WaitGroup
	for i := range out {
		var buf []byte
		buf = append(buf, "job"...)
		buf = append(buf, byte('0'+i))
		wg.Add(1)
		go func(b []byte) {
			defer wg.Done()
			<-gate
			out[i] = string(b)
		}(buf)
	}
	close(gate)
	wg.Wait()
	fmt.Println(out)
}
