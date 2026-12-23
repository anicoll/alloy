// sync_slot_safe: a goroutine reads the old value and is joined before the
// replacement.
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
	out := make(chan string)
	go func(old []byte) { out <- string(old) }(c.slots[0])
	fmt.Println(<-out)
	c.Put(0, []byte("bbbb"))
	fmt.Println(c.Sum(0))
}
