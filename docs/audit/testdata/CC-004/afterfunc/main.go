package main

import (
	"fmt"
	"time"
)

type Fresh struct{ slots [4][]byte }

func (c *Fresh) Put(i int, input []byte) {
	d := make([]byte, len(input))
	copy(d, input)
	c.slots[i] = d
}

func (c *Fresh) Sum(i int) int {
	t := 0
	for _, b := range c.slots[i] {
		t += int(b)
	}
	return t
}

func main() {
	c := &Fresh{}
	c.Put(0, []byte("abcd"))
	time.AfterFunc(0, func() { // reader runs on another goroutine via wg.Go
		for i := 0; i < 1000; i++ {
			fmt.Sprint(c.Sum(0))
		}
	})
	for i := 0; i < 1000; i++ {
		c.Put(0, []byte("wxyz"))
	}
	time.Sleep(time.Millisecond)
}
