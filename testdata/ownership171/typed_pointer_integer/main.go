// Command typed_pointer_integer keeps a pointer to a field of each record that it
// gets by computing with the record's address as an integer.
package main

import (
	"fmt"
	"unsafe"
)

type rec struct {
	name string
	next *rec
	n    int
}

func field(r *rec) *int {
	return (*int)(unsafe.Pointer(uintptr(unsafe.Pointer(r)) + unsafe.Offsetof(r.n)))
}

func main() {
	var kept []*int
	for i := range 4 {
		r := &rec{name: "x", n: i * i}
		kept = append(kept, field(r))
	}
	for _, p := range kept {
		fmt.Print(*p, " ")
	}
	fmt.Println()
}
