// lx_b_bufferowner_retain: bytes.NewBuffer takes ownership of the slice, and
// the buffers are read after the loop.
package main

import (
	"bytes"
	"fmt"
)

func fill(b []byte, v byte) {
	for i := range b {
		b[i] = v + byte(i)
	}
}

func main() {
	sizes := []int{3, 4, 3}
	var bufs []*bytes.Buffer
	for i, n := range sizes {
		b := make([]byte, n)
		fill(b, byte('a'+5*i))
		bufs = append(bufs, bytes.NewBuffer(b))
	}
	for _, x := range bufs {
		x.WriteByte('.')
		fmt.Println(x.String())
	}
}
