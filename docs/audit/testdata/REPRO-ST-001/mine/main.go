package main

import "fmt"

type Ring struct{ ents [2][]byte }

func (r *Ring) Store(i int, src []byte) {
	e := make([]byte, len(src))
	copy(e, src)
	r.ents[i] = e
}

// Peek returns the entry grown by k bytes. In plain Go this is a bounds
// panic once k exceeds cap, which is the caller's contract.
func (r *Ring) Peek(i, k int) (out string) {
	defer func() {
		if x := recover(); x != nil {
			out = "bounds-panic"
		}
	}()
	e := r.ents[i]
	return string(e[:len(e)+k])
}

func main() {
	var r Ring
	r.Store(1, []byte("SECRET-TOKEN"))
	r.Store(1, []byte("ok"))
	fmt.Printf("%q\n", r.Peek(1, 3))
}
