// The record holds no references, so nothing can be stored inside it. A callee
// stores it through a pointer to a local variable or to a field.
package main

import "fmt"

type point struct{ x, y int }

type set struct{ best *point }

func (s *set) offer(p *point) int {
	cur := p
	slot := &cur
	if s.best == nil || p.x%2 == 0 {
		slot = &s.best
	}
	*slot = cur
	return s.best.x
}

func main() {
	s := &set{}
	for i := range 6 {
		p := &point{x: i}
		p.y = s.offer(p)
		fmt.Print(p.x, s.best.x, s.best.y, " ")
	}
	fmt.Println()
}
