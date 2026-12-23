// Valid pattern (3) of package unsafe: the conversion to uintptr and back is one expression.
package main

import (
	"fmt"
	"unsafe"
)

type rec struct {
	name string
	n    int
}

var kept []*int

func count(r *rec) *int {
	return (*int)(unsafe.Pointer(uintptr(unsafe.Pointer(r)) + unsafe.Offsetof(r.n)))
}

func main() {
	for i := range 3 {
		r := &rec{name: "a", n: i}
		kept = append(kept, count(r))
	}
	for _, p := range kept {
		fmt.Print(*p, " ")
	}
	fmt.Println()
}
