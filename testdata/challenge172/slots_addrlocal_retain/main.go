// slots_addrlocal_retain: a local pointer to a slot is read before the
// replacement and the value is used after it.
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

func main() {
	c := &store{}
	c.Put(0, []byte("aaaaaa"))
	p := &c.slots[0]
	held := *p
	c.Put(0, []byte("bbbb"))
	fmt.Println(string(held))
	fmt.Println(c.Sum(0))
}
