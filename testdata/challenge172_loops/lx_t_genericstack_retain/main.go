// lx_t_genericstack_retain: a generic stack of pointers is popped after the
// loop.
package main

import "fmt"

type stack[T any] struct{ xs []T }

func (s *stack[T]) push(v T) { s.xs = append(s.xs, v) }

func (s *stack[T]) pop() T {
	v := s.xs[len(s.xs)-1]
	s.xs = s.xs[:len(s.xs)-1]
	return v
}

type frame struct {
	name string
	n    int
}

func main() {
	var s stack[*frame]
	var ids stack[int]
	for i, w := range []string{"f", "g", "h"} {
		f := &frame{w, i}
		ids.push(f.n)
		s.push(f)
	}
	fmt.Println(*s.pop(), *s.pop(), *s.pop(), ids.pop())
}
