// sx_zeroview_retain: an empty view of the old value can be extended again up
// to its capacity.
package main

import "fmt"

type stack struct {
	top [2][]byte
}

func (s *stack) Set(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	s.top[i] = d
}

func main() {
	s := &stack{}
	s.Set(0, []byte("hidden"))
	empty := s.top[0][:0]
	s.Set(0, []byte("seen"))
	fmt.Println(len(empty), cap(empty), string(empty[:cap(empty)]))
}
