package main

import "fmt"

type cache struct{ slots [4][]byte }

func (c *cache) put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

var caches = map[int]*cache{0: {}}

type src interface{ get() []byte }
type h[T any] struct{ id int }

func (x h[T]) get() []byte { return caches[x.id].slots[0] }
func main() {
	var s src = h[int]{}
	caches[0].put(0, []byte("aaaa"))
	old := s.get()
	caches[0].put(0, []byte("bbbb"))
	fmt.Println(string(old))
}
