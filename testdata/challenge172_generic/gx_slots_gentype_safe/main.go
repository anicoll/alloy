// gx_slots_gentype_safe: a generic cache, two instances, readers return integers.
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

type summer interface{ Sum(k string) int }

func main() {
	a := &cacheGentype[int]{}
	a.Put(0, 7, []byte("first value"))
	fmt.Println(a.Sum(7))
	a.Put(0, 8, []byte("second"))
	fmt.Println(a.Sum(7), a.Sum(8))
	b := &cacheGentype[string]{}
	b.Put(0, "x", []byte("first value"))
	b.Put(0, "y", []byte("second"))
	var s summer = b
	fmt.Println(s.Sum("x"), s.Sum("y"))
}
