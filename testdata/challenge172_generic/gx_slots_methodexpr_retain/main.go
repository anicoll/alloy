// gx_slots_methodexpr_retain: the reader is a method expression in a map.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type cacheMethodexpr struct{ slots [4][]byte }

func (c *cacheMethodexpr) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cacheMethodexpr) Sum(i int) int { return tally(c.slots[i]) }

func (c *cacheMethodexpr) Get(i int) []byte { return c.slots[i] }

var readers = map[string]func(*cacheMethodexpr, int) []byte{"get": (*cacheMethodexpr).Get}

func main() {
	c := &cacheMethodexpr{}
	c.Put(0, []byte("first value"))
	fmt.Println(c.Sum(0))
	old := readers["get"](c, 0)
	c.Put(0, []byte("second"))
	fmt.Println(string(old), c.Sum(0))
}
