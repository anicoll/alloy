// gx_slots_channel_retain: the array of slots is received from a channel.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type cacheChannel struct{ slots [4][]byte }

func (c *cacheChannel) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cacheChannel) Sum(i int) int { return tally(c.slots[i]) }

func main() {
	sent := [4][]byte{[]byte("first value")}
	ch := make(chan [4][]byte, 1)
	ch <- sent
	c := &cacheChannel{}
	c.slots = <-ch
	c.Put(0, []byte("second"))
	fmt.Println(string(sent[0]), c.Sum(0))
}
