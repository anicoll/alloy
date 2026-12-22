// gx_slots_genlog_retain: a generic container keeps slot values, called through an interface.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type cacheGenlog struct{ slots [4][]byte }

func (c *cacheGenlog) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cacheGenlog) Sum(i int) int { return tally(c.slots[i]) }

type history[T any] struct{ all []T }

func (h *history[T]) Add(v T) { h.all = append(h.all, v) }

type adder[T any] interface{ Add(v T) }

func (c *cacheGenlog) Save(i int, a adder[[]byte]) { a.Add(c.slots[i]) }

func main() {
	c := &cacheGenlog{}
	c.Put(0, []byte("first value"))
	fmt.Println(c.Sum(0))
	n := &history[int]{}
	n.Add(c.Sum(0))
	h := &history[[]byte]{}
	c.Save(0, h)
	c.Put(0, []byte("second"))
	fmt.Println(string(h.all[0]), n.all[0], c.Sum(0))
}
