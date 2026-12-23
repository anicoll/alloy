// sx_identity_retain: the program compares the address of the old and the new
// value; both are live, so they differ.
package main

import "fmt"

type watch struct {
	snap [1][]byte
}

func (w *watch) Put(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	w.snap[i] = d
}

func (w *watch) Changed(prev []byte) bool { return &prev[0] != &w.snap[0][0] }

func main() {
	w := &watch{}
	w.Put(0, []byte("same"))
	prev := w.snap[0]
	fmt.Println(w.Changed(prev))
	w.Put(0, []byte("same"))
	fmt.Println(w.Changed(prev))
}
