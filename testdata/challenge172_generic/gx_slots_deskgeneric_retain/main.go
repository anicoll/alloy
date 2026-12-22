// gx_slots_deskgeneric_retain: a generic second type shares the slot for one type argument, called by interface.
package main

import "fmt"

type text interface{ ~string | ~[]byte }

type raw []byte

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

type cacheDeskgeneric struct{ slots [4][]byte }

func (c *cacheDeskgeneric) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.slots[i] = d
}

func (c *cacheDeskgeneric) Sum(i int) int { return tally(c.slots[i]) }

type reader[T text] struct{ c *cacheDeskgeneric }

func (r reader[T]) Peek(i int) T { return T(r.c.slots[i]) }

type peeker[T any] interface{ Peek(i int) T }

func main() {
	c := &cacheDeskgeneric{}
	c.Put(0, []byte("first value"))
	fmt.Println(c.Sum(0))
	text := reader[string]{c}.Peek(0)
	var p peeker[raw] = reader[raw]{c}
	old := p.Peek(0)
	c.Put(0, []byte("second"))
	fmt.Println(text, string(old), c.Sum(0))
}
