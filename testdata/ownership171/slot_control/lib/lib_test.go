package lib

import "testing"

func (c *Cache) length(i int) int { return len(c.slots[i]) }

func TestPut(t *testing.T) {
	c := New()
	for _, v := range []string{"aaaa", "bb", "cccccc", ""} {
		c.Put(1, []byte(v))
		if got := string(c.CopyOut(nil, 1)); got != v || c.length(1) != len(v) {
			t.Errorf("Put(%q) reads back %q", v, got)
		}
	}
}
