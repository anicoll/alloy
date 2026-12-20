package main

import (
	"fmt"
	"sync"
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
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		snap := c.slots[0] // reader holds the current value
		close(have)
		<-again // properly synchronised: Put happens before this receive
		fmt.Println("reader sees", string(snap))
	}()
	<-have
	c.Put(0, []byte("new!")) // replaces the slot while the reader still holds "old!"
	close(again)
	wg.Wait()
}
