package main

import "fmt"

type Cache struct{ slots [4][]byte }

func (c *Cache) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}

// A reader goroutine takes the value, waits until the cache has replaced
// it, then reads. The channels order the steps deterministically.
func main() {
	in1 := make([]byte, 3)
	in1[0] = 1
	in2 := make([]byte, 3)
	in2[0] = 4
	var c Cache
	c.Put(0, in1)
	taken := make(chan bool)
	replaced := make(chan bool)
	done := make(chan int)
	go func() {
		held := c.slots[0]
		taken <- true
		<-replaced
		done <- int(held[0])
	}()
	<-taken
	c.Put(0, in2)
	replaced <- true
	fmt.Println(<-done)
}
