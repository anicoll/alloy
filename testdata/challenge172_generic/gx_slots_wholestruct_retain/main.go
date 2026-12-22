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

type cacheWholestruct struct{ slots [4][]byte }

func (c *cacheWholestruct) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cacheWholestruct) Sum(i int) int { return tally(c.slots[i]) }

type maker interface{ Fresh() cacheWholestruct }

type proto struct{ base cacheWholestruct }

func (p *proto) Fresh() cacheWholestruct { return p.base }

func main() {
	p := &proto{base: cacheWholestruct{slots: [4][]byte{[]byte("first value")}}}
	var m maker = p
	c := &cacheWholestruct{}
	*c = m.Fresh()
	c.Put(0, []byte("second"))
	fmt.Println(string(p.base.slots[0]), c.Sum(0))
}
