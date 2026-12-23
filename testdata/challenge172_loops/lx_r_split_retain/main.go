// lx_r_split_retain: bytes.Cut returns views of its argument and the second
// one is kept.
package main

import (
	"bytes"
	"fmt"
)

func main() {
	rows := []string{"k=v1", "key=v2", "q=v3"}
	var vals [][]byte
	for _, r := range rows {
		up := make([]byte, len(r))
		b := make([]byte, len(r))
		copy(b, r)
		for j := range up {
			up[j] = b[j] - 1
		}
		if up[0] == 0 {
			continue
		}
		_, v, _ := bytes.Cut(b, []byte("="))
		vals = append(vals, v)
	}
	fmt.Printf("%s\n", vals)
}
