package main

import "fmt"

type Item struct {
	ID    int
	Child *int
}

var sink int

// shadowed: the variable takes the element type's name, so the rewrite's
// `var Item []Item` would not compile.
func shadowed(n int) {
	for i := 0; i < 3; i++ {
		Item := make([]Item, n)
		Item[0].ID = i
		sink += Item[0].ID
	}
}

// constLength: the element type names a constant declared in the loop body,
// which the hoisted declaration cannot see.
func constLength(n int) {
	for i := 0; i < 3; i++ {
		const width = 2
		rows := make([][width]*int, n)
		sink += len(rows)
	}
}

// plain is the positive control.
func plain(n int) {
	for i := 0; i < 3; i++ {
		items := make([]Item, n)
		items[0].ID = i
		sink += items[0].ID
	}
}

type cache struct{ slots [4][]byte }

func (c *cache) sum(i int) int {
	t := 0
	for _, b := range c.slots[i] {
		t += int(b)
	}
	return t + len(c.slots[i])
}

// put's length names the outer slice that the new variable shadows.
func (c *cache) put(i int, d []byte) {
	{
		in := d
		d := make([]byte, len(d))
		copy(d, in)
		c.slots[i] = d
	}
}

func main() {
	shadowed(1 << 12)
	constLength(1 << 12)
	plain(1 << 12)
	c := &cache{}
	big := make([]byte, 1<<17)
	big[0] = 7
	c.put(1, big)
	c.put(1, big)
	fmt.Println(sink, c.sum(1))
}
