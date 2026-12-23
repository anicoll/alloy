// sx_formatter_retain: Fprint holds the old header as an operand while Format
// of an earlier operand puts twice.
package main

import (
	"fmt"
	"strings"
)

var log [3][]byte

func record(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	log[i] = d
}

type mark int

func (m mark) Format(f fmt.State, _ rune) {
	record(int(m), []byte("seen"))
	record(int(m), []byte("gone"))
	f.Write([]byte("<mark>"))
}

func main() {
	record(2, []byte("open"))
	var sb strings.Builder
	fmt.Fprintf(&sb, "%d|%s|%q", mark(2), log[2], log[2])
	fmt.Println(sb.String())
}
