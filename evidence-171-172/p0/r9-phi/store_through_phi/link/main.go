package main

import "fmt"

type P struct{ X, Y int }

type set struct{ best *P }

// offer keeps p when it beats the best so far and returns the winner's X.
func (s *set) offer(p *P) int {
	cur := p
	slot := &cur
	if s.best == nil || p.X%2 == 0 {
		slot = &s.best
	}
	*slot = cur
	return s.best.X
}

func main() {
	s := &set{}
	for i := range 6 {
		p := &P{X: i}
		p.Y = s.offer(p)
		fmt.Println(p.X, s.best.X, s.best.Y)
	}
}
