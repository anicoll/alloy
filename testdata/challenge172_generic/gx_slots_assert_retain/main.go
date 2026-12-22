// gx_slots_assert_retain: the array of slots is assigned from a type assertion.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type cacheAssert struct{ slots [4][]byte }

func (c *cacheAssert) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cacheAssert) Sum(i int) int { return tally(c.slots[i]) }

func restore(c *cacheAssert, v any) {
	if a, ok := v.([4][]byte); ok {
		c.slots = a
	}
}

func main() {
	var v any = [4][]byte{[]byte("first value")}
	c := &cacheAssert{}
	restore(c, v)
	c.Put(0, []byte("second"))
	fmt.Println(string(v.([4][]byte)[0]), c.Sum(0))
}
