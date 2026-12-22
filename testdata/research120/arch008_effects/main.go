// Command arch008_effects: a retention hidden behind a chain of eight
// call-result aliases, longer than effects.traceParam follows (ARCH-008).
// Stock output is "aaaa".
package main

import "fmt"

var sink []byte

func id(p []byte) []byte { return p }

func keep(p []byte) {
	r1 := id(p)
	r2 := id(r1)
	r3 := id(r2)
	r4 := id(r3)
	r5 := id(r4)
	r6 := id(r5)
	r7 := id(r6)
	r8 := id(r7)
	sink = r8
}

type Cache struct{ slots [4][]byte }

func (c *Cache) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}

func (c *Cache) Stash(i int) { keep(c.slots[i]) }

func main() {
	c := &Cache{}
	c.Put(0, []byte("aaaa"))
	c.Stash(0)
	c.Put(0, []byte("bbbb"))
	fmt.Println(string(sink))
}
