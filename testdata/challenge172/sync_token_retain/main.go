// sync_token_retain: the parent receives unrelated tokens that were already in
// the buffered channel; the readers run after the loop.
package main

import (
	"fmt"
	"sort"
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

// reader reads when gate opens and reports the end of that read on done.
func reader(b []byte, done chan<- bool, gate <-chan bool, out chan<- string) {
	<-gate
	out <- string(b)
	done <- true
}

func main() {
	done, gate, out := make(chan bool, 6), make(chan bool, 3), make(chan string, 3)
	done <- false
	done <- false
	done <- false
	var got []string
	for i := 0; i < 3; i++ {
		b := make([]byte, 6)
		fill(b, byte('a'+i))
		go reader(b, done, gate, out)
		<-done
	}
	for i := 0; i < 3; i++ {
		gate <- true
	}
	for i := 0; i < 3; i++ {
		got = append(got, <-out)
	}
	sort.Strings(got)
	fmt.Println(got)
}
