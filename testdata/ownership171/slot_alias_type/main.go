package main

import "fmt"

type cache struct{ slots [4][]byte }

func (c *cache) put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

type alias = cache

func get(a *alias) []byte { return a.slots[0] }

func main() {
	c := &cache{}
	c.put(0, []byte("aaaa"))
	old := get(c)
	c.put(0, []byte("bbbb"))
	fmt.Println(string(old))
}
