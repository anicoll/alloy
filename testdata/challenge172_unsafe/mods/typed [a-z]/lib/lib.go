// Package lib runs a sink over fresh records.
package lib

import "strings"

// Rec is one record.
type Rec struct {
	Name string
	Kid  *Rec
	N    int
}

// Sink receives the records of a round.
type Sink interface{ Take(items []Rec) }

// Run calls s once per size.
func Run[S Sink](s S, sizes []int) int {
	total := 0
	for i, n := range sizes {
		items := make([]Rec, n)
		for k := range items {
			total += len(items[k].Name) + items[k].N
			items[k].Name = strings.Repeat("x", k+1)
			items[k].N = 10*i + k
		}
		s.Take(items)
		total = total*3 + len(items)
	}
	return total
}
