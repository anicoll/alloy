// gx_slots_genericget_retain: the reader is called only on a value of type parameter type.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type cacheGenericget struct{ slots [4][]byte }

func (c *cacheGenericget) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cacheGenericget) Sum(i int) int { return tally(c.slots[i]) }

func (c *cacheGenericget) Get(i int) []byte { return c.slots[i] }

type getter interface{ Get(i int) []byte }

func peek[G getter](g G, i int) []byte { return g.Get(i) }

func main() {
	c := &cacheGenericget{}
	c.Put(0, []byte("first value"))
	fmt.Println(c.Sum(0))
	old := peek(c, 0)
	c.Put(0, []byte("second"))
	fmt.Println(string(old), string(peek(c, 0)))
}
