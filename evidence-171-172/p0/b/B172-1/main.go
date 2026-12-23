package main

type cache struct{ slots [1][]byte }

var slot *[]byte

func (c *cache) put(in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[0] = d
}

func (c *cache) publish() { slot = &c.slots[0] }

func main() {
	c := &cache{}
	c.put([]byte("a"))
	c.publish()
	old := *slot
	c.put([]byte("b"))
	println(string(old))
}
