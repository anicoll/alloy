// nx_t_lib_unseen_visitor: only the library is analysed; the program passes a visitor that keeps each record.
// Analysed: ./nx_t_lib_unseen_visitor/lib. Run: ./nx_t_lib_unseen_visitor/app.
// Package lib builds records.
package lib

// Rec is one record.
type Rec struct {
	N    int
	Self *Rec
}

// Visitor sees each record.
type Visitor interface{ See(r *Rec) }

// Sum adds.
type Sum struct{ T int }

// See adds.
func (s *Sum) See(r *Rec) { s.T += r.N }

func link(r *Rec) { r.Self = r }

// Each makes one record per number.
func Each(n int, v Visitor) {
	for i := range n {
		r := &Rec{}
		link(r)
		r.N = i + 1
		v.See(r)
	}
}

// Total uses Each with the harmless visitor.
func Total(n int) int {
	s := &Sum{}
	Each(n, s)
	return s.T
}
