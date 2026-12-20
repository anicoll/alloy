package main

import "fmt"

var sink int

type Leaf struct{ N int }

type Rec struct {
	ID    int
	Name  string
	Items []int
	Next  *Leaf
}

func total(r *Rec) int {
	t := r.ID + len(r.Name)
	for _, v := range r.Items {
		t += v
	}
	if r.Next != nil {
		t += r.Next.N
	}
	return t
}

// Every iteration's record, with its pointer and slice fields, is confined
// to that iteration.
func process(ids []int) {
	for _, id := range ids {
		r := &Rec{ID: id, Name: "rec", Items: []int{id, id + 1}, Next: &Leaf{N: id}}
		sink += total(r)
		sink += r.ID
	}
}

func main() {
	process([]int{1, 2, 3, 4})
	fmt.Println(sink)
}
