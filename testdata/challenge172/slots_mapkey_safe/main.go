// slots_mapkey_safe: as slots_mapkey_retain, but the key is the byte, not its
// address.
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

var index = map[byte]bool{}

func note(b []byte) { index[b[0]] = true }

func (c *store) Mark(i int) { note(c.slots[i]) }

func main() {
	c := &store{}
	c.Put(0, []byte("aaaaaa"))
	c.Mark(0)
	c.Put(0, []byte("bbbb"))
	for p := range index {
		fmt.Println(string(rune(p)))
	}
	fmt.Println(c.Sum(0))
}
