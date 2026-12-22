// Command own004_slot: the only reference that outlives the slot value is a
// pointer map key (OWN-004). Stock output is "a".
package main

import "fmt"

var seen = map[*byte]bool{}

func remember(b []byte) {
	if len(seen) == 0 {
		seen[&b[0]] = true
	}
}

type Cache struct{ slots [4][]byte }

func (c *Cache) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}

func (c *Cache) Note(i int) { remember(c.slots[i]) }

func main() {
	c := &Cache{}
	c.Put(0, []byte("aaaa"))
	c.Note(0)
	c.Put(0, []byte("bbbb"))
	for p := range seen {
		fmt.Println(string(rune(*p)))
	}
}
