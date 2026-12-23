// slots_addrparam_retain: the address of a slot is passed to a callee that
// returns the value.
package main

import "fmt"

type store struct {
	slots [3][]byte
}

func (c *store) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}

func (c *store) Sum(i int) int {
	t := 0
	for _, b := range c.slots[i] {
		t += int(b)
	}
	return t
}

func load(p *[]byte) []byte { return *p }

func main() {
	c := &store{}
	c.Put(0, []byte("aaaaaa"))
	held := load(&c.slots[0])
	c.Put(0, []byte("bbbb"))
	fmt.Println(string(held))
	fmt.Println(c.Sum(0))
}
