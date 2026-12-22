package cache

import (
	"fmt"
	"testing"
)

type getter interface{ get(i int) []byte }

func (c *Cache) get(i int) []byte { return c.slots[i] }

func TestOld(t *testing.T) {
	c := &Cache{}
	c.Put(0, []byte("first value"))
	var g getter = c
	old := g.get(0)
	c.Put(0, []byte("second"))
	fmt.Println("gx:", string(old), c.Len(0))
}
