// sx_handoff_retain: the worker receives the old value, and is told to read it
// only after the replacement.
package main

import "fmt"

var outbox [1][]byte

func put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	outbox[i] = d
}

func worker(in <-chan []byte, gate <-chan struct{}, out chan<- string) {
	b := <-in
	<-gate
	out <- string(b)
}

func main() {
	in, gate, out := make(chan []byte), make(chan struct{}), make(chan string)
	go worker(in, gate, out)
	put(0, []byte("parcel"))
	in <- outbox[0]
	put(0, []byte("letter"))
	gate <- struct{}{}
	fmt.Println(<-out, string(outbox[0]))
}
