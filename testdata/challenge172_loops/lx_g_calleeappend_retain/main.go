// lx_g_calleeappend_retain: the callee appends to its own copy of the header
// and stores the result, which may share the storage.
package main

import "fmt"

type out struct{ rows [][]byte }

func (o *out) add(b []byte) { o.rows = append(o.rows, append(b, ';')) }

func main() {
	var o out
	for _, w := range []string{"abcde", "fg", "hij"} {
		var buf []byte
		buf = append(buf, w...)
		o.add(buf)
	}
	fmt.Printf("%s\n", o.rows)
}
