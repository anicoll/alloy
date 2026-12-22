package main

import "fmt"

type cache struct{ slots [4][]byte }

func (c *cache) put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cache) putRet(i int, v []byte) int { c.put(i, v); return 0 }

func (c *cache) putStr(i int, v []byte) string { c.put(i, v); return "" }

func main() {
	c := &cache{}
	c.put(0, []byte("aaaa"))
	old := c.slots[0]
	fmt.Println(string(old) + c.putStr(0, []byte("bbbb")))
}
