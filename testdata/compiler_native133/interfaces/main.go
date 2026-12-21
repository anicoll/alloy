// Fixture for issue #133: interface boxing and dynamic calls.
// Run: go run ./testdata/compiler_native133/interfaces  (deterministic checksum)
package main

import (
	"bytes"
	"fmt"
	"io"
)

func sumBytes(b []byte) int {
	s := 0
	for _, c := range b {
		s += int(c)
	}
	return s
}

var sink any

// boxGlobal: the buffer is boxed into an interface stored at package
// level, so an interior alias survives the iteration.
func boxGlobal(msgs [][]byte) int {
	total := 0
	for _, m := range msgs {
		buf := make([]byte, len(m))
		copy(buf, m)
		sink = buf
		total += sumBytes(sink.([]byte))
	}
	return total
}

// concreteWrite: a concrete *bytes.Buffer writer copies the buffer;
// no interface conversion of the allocation itself.
func concreteWrite(msgs [][]byte) int {
	var w bytes.Buffer
	for _, m := range msgs {
		buf := make([]byte, len(m))
		copy(buf, m)
		w.Write(buf)
	}
	return w.Len()
}

// ifaceWrite: the writer is an interface; the call is dynamic and the
// callee's retention is an external question (io_no_retain contract).
func ifaceWrite(w io.Writer, msgs [][]byte) int {
	total := 0
	for _, m := range msgs {
		buf := make([]byte, len(m))
		copy(buf, m)
		n, _ := w.Write(buf)
		total += n
	}
	return total
}

func main() {
	msgs := [][]byte{[]byte("hello"), []byte("world!")}
	var out bytes.Buffer
	fmt.Println(boxGlobal(msgs) + concreteWrite(msgs) + ifaceWrite(&out, msgs))
}
