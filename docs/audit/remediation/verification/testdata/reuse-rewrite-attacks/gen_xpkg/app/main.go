package main

import (
	"fmt"

	"scratch/lib"
)

type Drop struct{}

func (Drop) Keep(b []byte) {}

type Hold struct{ all [][]byte }

func (h *Hold) Keep(b []byte) { h.all = append(h.all, b) }

func main() {
	lib.Run(Drop{}, 3)
	h := &Hold{}
	lib.Run(h, 3)
	fmt.Printf("%q\n", h.all)
}
