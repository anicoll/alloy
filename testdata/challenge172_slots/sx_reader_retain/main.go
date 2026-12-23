// sx_reader_retain: bytes.NewReader keeps the old value and reads it after the
// replacement.
package main

import (
	"bytes"
	"fmt"
	"io"
)

type spool struct {
	jobs [2][]byte
}

func (s *spool) Queue(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	s.jobs[i] = d
}

func (s *spool) Open(i int) io.Reader { return bytes.NewReader(s.jobs[i]) }

func main() {
	s := &spool{}
	s.Queue(0, []byte("print me"))
	r := s.Open(0)
	s.Queue(0, []byte("cancel"))
	b, err := io.ReadAll(r)
	fmt.Println(string(b), err)
}
