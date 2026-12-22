package main

import (
	"fmt"

	"example.com/ux/typedexternal/lib"
)

type sum struct{ n int }

func (s *sum) Take(items []lib.Rec) { s.n += items[0].N }

func main() {
	s := &sum{}
	fmt.Println(lib.Run(s, []int{4, 3, 2, 4}), s.n)
}
