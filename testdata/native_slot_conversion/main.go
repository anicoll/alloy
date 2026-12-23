// Correct program: a slot is replaced with copies of converted strings.
package main

type store struct {
	slots [3][]byte
}

func (c *store) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}

func main() {
	c := &store{}
	for _, s := range []string{"one", "", "three"} {
		c.Put(1, []byte(s))
		println(len(c.slots[1]))
	}
}
