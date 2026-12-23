// gx_slots_gentype_retain: a generic cache whose reader is used by one instance, through an interface.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type cacheGentype[K comparable] struct {
	keys  [4]K
	slots [4][]byte
}

func (c *cacheGentype[K]) Put(i int, k K, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
	c.keys[i] = k
}

func (c *cacheGentype[K]) Sum(k K) int {
	for i := range c.keys {
		if c.keys[i] == k {
			return tally(c.slots[i])
		}
	}
	return -1
}

func (c *cacheGentype[K]) Find(k K) []byte {
	for i := range c.keys {
		if c.keys[i] == k {
			return c.slots[i]
		}
	}
	return nil
}

type finder[K any] interface{ Find(k K) []byte }

func main() {
	a := &cacheGentype[int]{}
	a.Put(0, 7, []byte("first value"))
	a.Put(0, 8, []byte("second"))
	fmt.Println(a.Sum(7), a.Sum(8))
	b := &cacheGentype[string]{}
	b.Put(0, "x", []byte("first value"))
	var f finder[string] = b
	old := f.Find("x")
	b.Put(0, "y", []byte("second"))
	fmt.Println(string(old), string(f.Find("y")))
}
