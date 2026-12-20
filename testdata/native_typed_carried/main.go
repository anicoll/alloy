package main

import "fmt"

var sink int

type Leaf struct{ N int }

type Rec struct {
	ID   int
	Next *Leaf
}

func weigh(r *Rec) int { return r.ID + r.Next.N }

// The previous iteration's record is read in the next one, so the record
// cannot be reused across iterations.
func process(ids []int) {
	var prev *Rec
	for _, id := range ids {
		r := &Rec{ID: id, Next: &Leaf{N: id}}
		if prev != nil {
			sink += weigh(prev)
		}
		prev = r
	}
}

func main() {
	process([]int{1, 2, 3, 4})
	fmt.Println(sink)
}
