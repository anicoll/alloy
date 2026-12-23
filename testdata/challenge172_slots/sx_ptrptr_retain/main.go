// sx_ptrptr_retain: the container is reached through a pointer to a pointer on
// both sides.
package main

import "fmt"

type state struct {
	v [2][]byte
}

func (s *state) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	s.v[i] = d
}

func advance(pp **state) { (*pp).Put(0, []byte("next")) }

func current(pp **state) []byte { return (*pp).v[0] }

func main() {
	s := &state{}
	pp := &s
	s.Put(0, []byte("prev"))
	was := current(pp)
	advance(pp)
	fmt.Println(string(was), string(current(pp)))
}
