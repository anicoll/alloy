package slottest

import "testing"

func TestGet(t *testing.T) {
	c := &Cache{}
	Fill(c, []byte("aaaa"))
	old := c.Get(0)
	Fill(c, []byte("bbbb"))
	if string(old) != "aaaa" {
		t.Fatalf("old = %q", old)
	}
}
