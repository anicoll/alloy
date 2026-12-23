package main

import (
	"fmt"

	loop "example.com/ux/work.test/loop_test"
)

type sum struct{ n int }

func (s *sum) Take(b []byte) { s.n += int(b[1]) }

func main() {
	s := &sum{}
	fmt.Println(loop.Run(s, []int{48, 40, 33, 48}), s.n)
}
