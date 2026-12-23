package main

import "fmt"

func sum(p []byte) (n int) {
	for _, c := range p {
		n += int(c)
	}
	return n
}

type cache struct{ slots [2][]byte }

func (c *cache) putZero(i int, d []byte) {
	{
		d := make([]byte, len(d))
		copy(d, d)
		c.slots[i] = d
	}
}

func main() {
	c := &cache{}
	c.putZero(0, []byte("aaa"))
	c.slots[0][1] = 7
	c.putZero(0, []byte("bbb"))
	fmt.Println(sum(c.slots[0]))
}
