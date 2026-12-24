package main

import (
	"bytes"
	"fmt"
	"runtime"
	"runtime/debug"
)

type encoder struct{ buf []byte }

func (e *encoder) encode(s string) []byte {
	e.buf = e.buf[:0]
	e.buf = append(e.buf, s...)
	return bytes.Clone(e.buf)
}

func main() {
	runtime.GOMAXPROCS(1)
	debug.SetGCPercent(-1)
	e := &encoder{buf: make([]byte, 0, 64)}
	x := e.encode("alice")
	y := e.encode("bob")
	fmt.Println(string(x), string(y))
}
