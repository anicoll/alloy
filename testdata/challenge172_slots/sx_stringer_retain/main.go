// sx_stringer_retain: fmt holds the old header as its second operand while
// String of the first one puts.
package main

import "fmt"

type status struct {
	line [1][]byte
}

func (s *status) Set(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	s.line[i] = d
}

type ticker struct{ s *status }

func (t ticker) String() string {
	t.s.Set(0, []byte("tick"))
	return "ticker"
}

func main() {
	s := &status{}
	s.Set(0, []byte("idle"))
	fmt.Printf("%v %s\n", ticker{s}, s.line[0])
	fmt.Printf("%s\n", s.line[0])
}
