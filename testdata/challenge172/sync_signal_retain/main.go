// sync_signal_retain: the goroutine signals, then reads after the loop ends.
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

// reader signals, then reads.
func reader(b []byte, done chan<- bool, gate <-chan bool, out chan<- string) {
	done <- true
	<-gate
	out <- string(b)
}

func main() {
	done, gate, out := make(chan bool), make(chan bool), make(chan string, 3)
	var got []string
	for i := 0; i < 3; i++ {
		b := make([]byte, 6)
		fill(b, byte('a'+i))
		go reader(b, done, gate, out)
		<-done
	}
	close(gate)
	for i := 0; i < 3; i++ {
		got = append(got, <-out)
	}
	sort.Strings(got)
	fmt.Println(got)
}
