// sync_wggo_safe: goroutines started with WaitGroup.Go are joined at once.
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
	out := make(chan string, 3)
	var got []string
	for i := 0; i < 3; i++ {
		b := make([]byte, 6)
		fill(b, byte('a'+i))
		var wg sync.WaitGroup
		wg.Go(func() { out <- string(b) })
		wg.Wait()
	}
	for i := 0; i < 3; i++ {
		got = append(got, <-out)
	}
	sort.Strings(got)
	fmt.Println(got)
}
