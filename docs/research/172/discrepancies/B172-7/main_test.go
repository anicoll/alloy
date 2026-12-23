package main

import "testing"

func TestOldValue(t *testing.T) {
	c := &cache{}
	c.put([]byte("a"))
	old := c.slots[0]
	c.put([]byte("b"))
	if string(old) != "a" {
		t.Fatalf("the old value became %q", old)
	}
}
