package main

import "fmt"

type Record struct {
	ID   int
	Name string
	Data []byte
}

type Cache[T any] struct {
	slots [4][]byte
	n     T
}

// Put stores a fresh copy; nothing but Sum reads a slot, and Sum only reads.
func (c *Cache[T]) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}

func (c *Cache[T]) Sum(i int) int {
	t := len(c.slots[i])
	for _, b := range c.slots[i] {
		t += int(b)
	}
	return t
}

//go:noinline
func consume(b []byte) int {
	t := 0
	for _, c := range b {
		t += int(c)
	}
	return t
}

//go:noinline
func decode(r *Record, in string) {
	r.ID = len(in)
	r.Name = in
	r.Data = nil
}

//go:noinline
func use(r *Record) int { return r.ID + len(r.Name) + len(r.Data) }

// Bytes: two byte buffers (a region cohort) and a growth buffer per iteration.
func Bytes[S ~string](msgs []S) int {
	total := 0
	for _, m := range msgs {
		a := make([]byte, len(m)+1)
		copy(a, string(m))
		b := make([]byte, len(m)+2)
		copy(b, string(m))
		total += consume(a) + consume(b)

		var g []byte
		g = append(g, string(m)...)
		g = append(g, '!')
		total += consume(g)
	}
	return total
}

// Typed: a confined record and a confined typed slice.
func Typed[S ~string](msgs []S) int {
	total := 0
	for _, m := range msgs {
		r := &Record{}
		decode(r, string(m))
		total += use(r)
		items := make([]Record, len(m))
		for i := range items {
			decode(&items[i], string(m)[i:i+1])
		}
		for i := range items {
			total += use(&items[i])
		}
	}
	return total
}

func main() {
	msgs := []string{"alpha", "be", "gamma", "d", "epsilon", "zeta", "eta", "theta", "iota"}
	var c Cache[int]
	n := Bytes(msgs) + Typed(msgs)
	for r, m := range msgs {
		c.Put(r%4, []byte(m))
		n += c.Sum(r % 4)
	}
	fmt.Println(n)
}
