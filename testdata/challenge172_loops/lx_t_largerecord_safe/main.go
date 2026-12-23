// lx_t_largerecord_safe: a record too large for the stack is made with new,
// partly filled and summed.
package main

import "fmt"

type table struct {
	name string
	next *table
	rows [9000]int
}

func (t *table) total() int {
	s := len(t.name)
	for _, r := range t.rows {
		s += r
	}
	if t.next != nil {
		s++
	}
	return s
}

func main() {
	names := []string{"one", "three", "x"}
	for i, n := range names {
		t := new(table)
		before := t.total()
		t.name = n
		for j := i; j < 9000; j += 1000 {
			t.rows[j] = j
		}
		fmt.Println(before, t.total())
	}
}
