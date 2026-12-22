// gx_slots_wholestruct_retain: the whole struct is assigned from an interface method result.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type cache struct{ slots [4][]byte }

func (c *cache) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cache) Sum(i int) int { return tally(c.slots[i]) }

type maker interface{ Fresh() cache }

type proto struct{ base cache }

func (p *proto) Fresh() cache { return p.base }

func main() {
	p := &proto{base: cache{slots: [4][]byte{[]byte("first value")}}}
	var m maker = p
	c := &cache{}
	*c = m.Fresh()
	c.Put(0, []byte("second"))
	fmt.Println(string(p.base.slots[0]), c.Sum(0))
}
