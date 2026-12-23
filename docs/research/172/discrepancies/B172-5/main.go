package main

type cache struct{ slots [1][]byte }

func (c *cache) put(in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[0] = d
}

func main() {
	s := make([]cache, 1)
	s[0].put([]byte("a"))
	big := append(s, cache{})
	big[0].put([]byte("b"))
	println(string(s[0].slots[0]))
}
