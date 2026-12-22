// sx_testfile_retain: the program itself keeps nothing, but its test holds the
// first value over a second put; run with go test.
package main

import "fmt"

type memo struct {
	cells [2][]byte
}

func (m *memo) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	m.cells[i] = d
}

func main() {
	m := &memo{}
	m.Put(0, []byte("one"))
	m.Put(0, []byte("two"))
	fmt.Println(string(m.cells[0]))
}
