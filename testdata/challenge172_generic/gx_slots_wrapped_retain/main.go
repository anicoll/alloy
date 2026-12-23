// gx_slots_wrapped_retain: a generic wrapper calls the reader on its type parameter; only the wrapper becomes an interface.
package main

import "fmt"

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type cacheWrapped struct{ slots [4][]byte }

func (c *cacheWrapped) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cacheWrapped) Sum(i int) int { return tally(c.slots[i]) }

func (c *cacheWrapped) Get(i int) []byte { return c.slots[i] }

type source interface{ Get(i int) []byte }

type wrap[S source] struct{ in S }

func (w wrap[S]) Read() []byte { return w.in.Get(0) }

type opener interface{ Read() []byte }

func main() {
	c := &cacheWrapped{}
	c.Put(0, []byte("first value"))
	fmt.Println(c.Sum(0))
	var o opener = wrap[*cacheWrapped]{c}
	old := o.Read()
	c.Put(0, []byte("second"))
	fmt.Println(string(old), c.Sum(0))
}
