// gx_slots_genericset_retain: a generic setter adopts for a slice and copies for a string.
package main

import "fmt"

type text interface{ ~string | ~[]byte }

type raw []byte

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type cacheGenericset struct{ slots [4][]byte }

func (c *cacheGenericset) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cacheGenericset) Sum(i int) int { return tally(c.slots[i]) }

func adopt[T text](c *cacheGenericset, i int, v T) { c.slots[i] = []byte(v) }

func with[T any](f func(*cacheGenericset, int, T), c *cacheGenericset, v T) { f(c, 0, v) }

func main() {
	c := &cacheGenericset{}
	adopt(c, 1, "a string")
	mine := raw("first value")
	with(adopt[raw], c, mine)
	c.Put(0, []byte("second"))
	fmt.Println(string(mine), c.Sum(0), c.Sum(1))
}
