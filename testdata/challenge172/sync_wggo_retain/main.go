// sync_wggo_retain: goroutines started with WaitGroup.Go read after the loop.
package main

import (
	"fmt"
	"sort"
	"sync"
)

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v
	}
}

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

func main() {
	gate, out := make(chan bool), make(chan string, 3)
	var wg sync.WaitGroup
	var got []string
	for i := 0; i < 3; i++ {
		b := make([]byte, 6)
		fill(b, byte('a'+i))
		wg.Go(func() {
			<-gate
			out <- string(b)
		})
	}
	close(gate)
	for i := 0; i < 3; i++ {
		got = append(got, <-out)
	}
	wg.Wait()
	sort.Strings(got)
	fmt.Println(got)
}
