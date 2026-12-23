// sx_callerframes_retain: the parameter p of the outermost frame is the old
// value; it is read after a put three calls further down.
package main

import "fmt"

type session struct {
	bufs [3][]byte
}

func (s *session) set(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	s.bufs[i] = d
}

func (s *session) refresh(n int) { s.set(1, []byte{byte('0' + n), 'n', 'e', 'w'}) }

func (s *session) step(n int) { s.refresh(n + 1) }

func (s *session) handle(p []byte) int {
	s.step(len(p))
	n := 0
	for _, b := range p {
		n = n*3 + int(b)
	}
	return n
}

func main() {
	s := new(session)
	s.set(1, []byte("alpha"))
	fmt.Println(s.handle(s.bufs[1]))
	fmt.Println(string(s.bufs[1]))
}
