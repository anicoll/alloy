// slots_addrfield_retain: a local struct holds the address of a slot.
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

type view struct{ at *[]byte }

func main() {
	c := &store{}
	c.Put(0, []byte("aaaaaa"))
	v := view{&c.slots[0]}
	held := *v.at
	c.Put(0, []byte("bbbb"))
	fmt.Println(string(held))
	fmt.Println(c.Sum(0))
}
