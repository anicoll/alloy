// The positive control: the test files declare methods and functions, but no call
// here has another callee in the test build.
package main

import (
	"fmt"

	"example.com/testfilescontrol/p"
)

type rec struct {
	name string
	n    int
}

type meter struct {
	p.Meter
	last int
}

func (m *meter) note(r *rec) { m.last = r.n }

func bytes(m *meter, sizes []int) (total int) {
	for i, n := range sizes {
		b := make([]byte, n)
		for j := range b {
			b[j] = byte('a' + i)
		}
		m.Take(b)
		total = total*3 + int(b[n-1])
	}
	return total
}

func growth(m *meter, sizes []int) (total int) {
	for i, n := range sizes {
		var b []byte
		for range n {
			b = append(b, byte('a'+i))
		}
		m.Take(b)
		total = total*3 + int(b[n-1])
	}
	return total
}

func typed(m *meter, names []string) (total int) {
	for i, name := range names {
		r := &rec{name: name}
		r.n = i
		m.note(r)
		total = total*3 + len(r.name) + r.n
	}
	return total
}

func cohort(m *meter, sizes []int) (total int) {
	for i, n := range sizes {
		b := make([]byte, n)
		c := make([]byte, n)
		for j := range b {
			b[j] = byte('a' + i)
		}
		copy(c, b)
		m.Take(b)
		total = total*3 + int(b[n-1]) + int(c[0])
	}
	return total
}

func all() string {
	m, sizes := &meter{}, []int{8, 5, 8}
	return fmt.Sprint(bytes(m, sizes), growth(m, sizes), typed(m, []string{"a", "bb", "ccc"}), cohort(m, sizes), m.N(), m.last)
}

func main() { fmt.Println(all()) }
