// sync_descendant_safe: the child joins the goroutine that reads.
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

// child is joined by the parent; the goroutine it starts is joined too.
func child(b []byte, wg *sync.WaitGroup, gate <-chan bool, out chan<- string) {
	defer wg.Done()
	inner := make(chan bool)
	go func() {
		out <- string(b)
		close(inner)
	}()
	<-inner
}

func main() {
	gate, out := make(chan bool), make(chan string, 3)
	var got []string
	for i := 0; i < 3; i++ {
		b := make([]byte, 6)
		fill(b, byte('a'+i))
		var wg sync.WaitGroup
		wg.Add(1)
		go child(b, &wg, gate, out)
		wg.Wait()
	}
	close(gate)
	for i := 0; i < 3; i++ {
		got = append(got, <-out)
	}
	sort.Strings(got)
	fmt.Println(got)
}
