package main

import (
	"fmt"

	"example.com/x/lib"
)

type V interface{ Visit(int) }

func main() {
	s := &lib.S{}
	var v V = s
	s.Cb = v.Visit
	v.Visit(100)
	fmt.Println("heap MiB at deepest point:", lib.Peak, lib.Sum)
}
