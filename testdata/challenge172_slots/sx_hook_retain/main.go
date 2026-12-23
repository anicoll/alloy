// sx_hook_retain: cur is held across a call through a function field, and the
// function puts into the same slot.
package main

import "fmt"

type conn struct {
	frame [2][]byte
}

func (c *conn) store(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	c.frame[i] = d
}

type server struct {
	conn
	onRead func()
}

func (s *server) serve() string {
	cur := s.frame[0]
	if s.onRead != nil {
		s.onRead()
	}
	return string(cur)
}

func main() {
	s := &server{}
	s.store(0, []byte("request"))
	s.onRead = func() { s.store(0, []byte("pinged!")) }
	fmt.Println(s.serve())
	s.onRead = nil
	fmt.Println(s.serve())
}
