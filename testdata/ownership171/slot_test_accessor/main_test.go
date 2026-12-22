package main

import "testing"

func (c *cache) get(i int) []byte { return c.slots[i] }

func TestOldValueIsKept(t *testing.T) {
	c := &cache{}
	c.put(0, []byte("aaaa"))
	old := c.get(0)
	c.put(0, []byte("bbbb"))
	if string(old) != "aaaa" {
		t.Errorf("the replaced value changed to %q", old)
	}
}
