// gx_slots_convert_retain: the array of slots is assigned from a conversion.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type cacheConvert struct{ slots [4][]byte }

func (c *cacheConvert) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cacheConvert) Sum(i int) int { return tally(c.slots[i]) }

type tableConvert [4][]byte

func main() {
	t := tableConvert{[]byte("first value"), []byte("other")}
	c := &cacheConvert{}
	c.slots = [4][]byte(t)
	c.Put(0, []byte("second"))
	fmt.Println(string(t[0]), c.Sum(0), c.Sum(1))
}
