package main

import (
	"fmt"
	"sync"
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

func run(f func()) { go f() }

func main() {
	c := &Fresh{}
	c.Put(0, []byte("abcd"))
	var wg sync.WaitGroup
	wg.Add(1)
	run(func() {
		defer wg.Done()
		for i := 0; i < 1000; i++ {
			fmt.Sprint(c.Sum(0))
		}
	})
	for i := 0; i < 1000; i++ {
		c.Put(0, []byte("wxyz"))
	}
	wg.Wait()
}
