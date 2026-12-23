// lx_g_comparelast_retain: the buffer of the round before is compared with the
// current one.
package main

import (
	"bytes"
	"fmt"
)

func main() {
	rows := []string{"aa", "aa", "ab", "ab", "ba"}
	var last []byte
	dups := 0
	for _, r := range rows {
		var buf []byte
		buf = append(buf, r...)
		if bytes.Equal(last, buf) {
			dups++
		}
		last = buf
	}
	fmt.Println(dups)
}
