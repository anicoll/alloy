package main

type cache struct{ slots [1][]byte }

func (c *cache) put(in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[0] = d
}

func apply(f func()) { f() }

func main() {
	c := &cache{}
	c.put([]byte("a"))
	old := c.slots[0]
	apply(func() { c.put([]byte("b")) })
	println(string(old))
}
