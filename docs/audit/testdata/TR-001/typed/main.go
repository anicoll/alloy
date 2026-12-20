package main

import "fmt"

type Rec struct {
	ID   int
	Next *Rec
}

type Sink interface{ Take(*Rec) }
type Keep struct{ got []*Rec }

func (k *Keep) Take(r *Rec) { k.got = append(k.got, r) }

type Drop struct{ n int }

func (d *Drop) Take(r *Rec) { d.n += r.ID }

func run[S Sink](s S, n int) {
	for i := 0; i < n; i++ {
		r := &Rec{ID: i + 1}
		s.Take(r)
	}
}

func main() {
	d := &Drop{}
	k := &Keep{}
	run(d, 3)
	run(k, 3)
	for _, g := range k.got {
		fmt.Println(g.ID)
	}
	fmt.Println(d.n)
}
