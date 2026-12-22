// slots_history_retain: the first generation of a slot is still held after
// three replacements.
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

var history [][]byte

func (c *store) Log(i int) { history = append(history, c.slots[i]) }

func main() {
	c := &store{}
	for _, s := range []string{"generation1", "gen2", "generatn3", "g4"} {
		c.Put(1, []byte(s))
		if len(history) == 0 {
			c.Log(1)
		}
	}
	fmt.Println(string(history[0]), c.Sum(1))
}
