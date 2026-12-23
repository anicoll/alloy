// sx_writer_retain: the writer given the old value replaces the slot before it
// consumes its argument.
package main

import (
	"fmt"
	"io"
)

type duplex struct {
	buf [2][]byte
}

func (x *duplex) Fill(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	x.buf[i] = d
}

type echo struct {
	x   *duplex
	got []string
}

func (e *echo) Write(p []byte) (int, error) {
	e.x.Fill(0, []byte("ack"))
	e.got = append(e.got, string(p))
	return len(p), nil
}

func flush(w io.Writer, x *duplex) {
	w.Write(x.buf[0])
}

func main() {
	x := &duplex{}
	x.Fill(0, []byte("syn-1"))
	e := &echo{x: x}
	flush(e, x)
	flush(e, x)
	fmt.Println(e.got)
}
