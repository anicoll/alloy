// slots_alias9_retain: the ninth call-result alias of a slot value is kept.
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

var kept []byte

func clip(b []byte) []byte { return b[:len(b)-1] }

func follow(b []byte) {
	a1 := clip(b)
	a2 := clip(a1)
	a3 := clip(a2)
	a4 := clip(a3)
	a5 := clip(a4)
	a6 := clip(a5)
	a7 := clip(a6)
	a8 := clip(a7)
	a9 := clip(a8)
	kept = a9
}

func (c *store) Mark(i int) { follow(c.slots[i]) }

func main() {
	c := &store{}
	c.Put(0, []byte("aaaaaaaaaaaaaaaa"))
	c.Mark(0)
	c.Put(0, []byte("bbbbbbbbbbbb"))
	fmt.Println(string(kept))
	fmt.Println(c.Sum(0))
}
