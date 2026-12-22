// lx_g_fields_retain: bytes.Fields returns views of the buffer, and they are
// kept.
package main

import (
	"bytes"
	"fmt"
)

func main() {
	rows := []string{"to be", "or not", "at all"}
	var toks [][]byte
	for _, r := range rows {
		var buf []byte
		buf = append(buf, r...)
		toks = append(toks, bytes.Fields(buf)...)
	}
	fmt.Printf("%s\n", toks)
}
