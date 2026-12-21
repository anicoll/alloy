package main

import "fmt"

type Record struct {
	ID   int
	Name string
	Data []byte
}

type Cache struct{ slots [4][]byte }

// Put stores a fresh copy; nothing but Sum reads a slot, and Sum only reads.
func (c *Cache) Put(i int, in []byte) {
	d := make([]byte, len(in))
	copy(d, in)
	c.slots[i] = d
}

func (c *Cache) Sum(i int) int {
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
func Bytes(msgs []string) int {
	total := 0
	for _, m := range msgs {
		a := make([]byte, len(m)+1)
		copy(a, m)
		b := make([]byte, len(m)+2)
		copy(b, m)
		total += consume(a) + consume(b)

		var g []byte
		g = append(g, m...)
		g = append(g, '!')
		total += consume(g)
	}
	return total
}

// Typed: a confined record and a confined typed slice.
func Typed(msgs []string) int {
	total := 0
	for _, m := range msgs {
		type Loc struct {
			ID   int
			Name string
			P    *int
		}
		r := &Loc{}
		r.ID, r.Name = len(m), m
		total += r.ID + len(r.Name)
		items := make([]Loc, len(m))
		for i := range items {
			items[i].ID, items[i].Name = i, m
		}
		for i := range items {
			total += items[i].ID + len(items[i].Name)
		}
		v := new(Loc)
		v.Name = m
		total += len(v.Name)
	}
	return total
}

func main() {
	msgs := []string{"alpha", "be", "gamma", "d", "epsilon", "zeta", "eta", "theta", "iota"}
	var c Cache
	n := Bytes(msgs) + Typed(msgs)
	for r, m := range msgs {
		c.Put(r%4, []byte(m))
		n += c.Sum(r % 4)
	}
	fmt.Println(n)
}
