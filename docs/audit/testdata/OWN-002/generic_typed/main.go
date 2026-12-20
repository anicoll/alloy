package main

import "fmt"

type Rec struct {
	name string
	data []byte
	next *Rec
}

var kept []*Rec

type Benign struct{}

func (Benign) Keep(r *Rec) {}

type Retain struct{}

func (Retain) Keep(r *Rec) { kept = append(kept, r) }

type Keeper interface{ Keep(*Rec) }

func Run[T Keeper](k T, n int) {
	for i := 0; i < n; i++ {
		r := &Rec{name: fmt.Sprint("r", i)}
		k.Keep(r)
	}
}

func main() {
	Run(Benign{}, 3)
	Run(Retain{}, 3)
	for _, r := range kept {
		fmt.Println(r.name)
	}
}
