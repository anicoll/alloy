// Command slot_fieldaddr: the address of the slot array is published, so old
// slot values stay reachable.
package main

import "fmt"

type cache struct{ slots [4][]byte }

var sink *[4][]byte

func (c *cache) put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cache) publish() { sink = &c.slots }

func main() {
	c := &cache{}
	c.put(0, []byte("aaaa"))
	c.publish()
	old := sink[0]
	c.put(0, []byte("bbbb"))
	fmt.Println(string(old))
}
