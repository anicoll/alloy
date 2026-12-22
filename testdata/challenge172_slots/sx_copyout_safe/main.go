// sx_copyout_safe: the old value is copied into another buffer before the put.
package main

import "fmt"

type sensor struct {
	raw [2][]byte
}

func (s *sensor) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	s.raw[i] = d
}

func (s *sensor) ReadInto(dst []byte, i int) int { return copy(dst, s.raw[i]) }

func main() {
	s := &sensor{}
	var out [8]byte
	s.Put(1, []byte("t=21"))
	n := s.ReadInto(out[:], 1)
	s.Put(1, []byte("t=35"))
	fmt.Println(string(out[:n]), string(s.raw[1]))
}
