// lx_t_goroutine_retain: the goroutines read their records after the loop has
// ended.
package main

import (
	"fmt"
	"sync"
)

type job struct {
	name string
	out  int
}

func main() {
	gate := make(chan bool)
	res := make([]string, 3)
	var wg sync.WaitGroup
	for i := range res {
		j := &job{name: fmt.Sprint("j", i)}
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-gate
			res[i] = j.name
		}()
	}
	close(gate)
	wg.Wait()
	fmt.Println(res)
}
