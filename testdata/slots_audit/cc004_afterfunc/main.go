package main

import (
	"fmt"
	"time"
)

type Cell struct{ slots [2][]byte }

func (c *Cell) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}

func main() {
	c := &Cell{}
	c.Put(0, []byte("old!"))
	have := make(chan struct{})
	again := make(chan struct{})
	done := make(chan struct{})
	time.AfterFunc(0, func() {
		snap := c.slots[0] // reader holds the current value
		close(have)
		<-again // ordered by channels: Put happens before this receive
		fmt.Println("reader sees", string(snap))
		close(done)
	})
	<-have
	c.Put(0, []byte("new!"))
	close(again)
	<-done
}
