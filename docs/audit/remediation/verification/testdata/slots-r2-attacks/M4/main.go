package main

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

var torn atomic.Int64
var _ = time.Now
var _ = fmt.Sprint
var _ context.Context
var _ sync.Mutex

type Fresh struct{ slots [4][]byte }

func (c *Fresh) Put(i int, input []byte) {
	d := make([]byte, len(input))
	copy(d, input)
	c.slots[i] = d
}
func (c *Fresh) Check(i int) {
	s := c.slots[i]
	for _, b := range s {
		if b != s[0] {
			torn.Add(1)
			return
		}
	}
}
func (c *Fresh) Loop() {
	for i := 0; i < 200000; i++ {
		c.Check(0)
	}
}

var A = make([]byte, 65536)
var B = make([]byte, 65536)

func init() {
	for i := range A {
		A[i] = 1
		B[i] = 2
	}
}
func driver(c *Fresh) {
	for i := 0; i < 20000; i++ {
		if i%2 == 0 {
			c.Put(0, A)
		} else {
			c.Put(0, B)
		}
	}
	time.Sleep(20 * time.Millisecond)
}
func report() { fmt.Println("torn>0:", torn.Load() > 0) }

type Job struct{ f func() }

func start(j Job, wg *sync.WaitGroup) {
	wg.Add(1)
	go func() { defer wg.Done(); j.f() }()
}

func main() {
	c := &Fresh{}
	c.Put(0, A)
	var wg sync.WaitGroup
	start(Job{c.Loop}, &wg)
	driver(c)
	wg.Wait()
	report()
}
