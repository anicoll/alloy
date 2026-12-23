// ux_growth_callee_retain: a helper keeps the address it computed in a
// list.
package main

import (
	"fmt"
	"unsafe"
)

func tally(b []byte) int {
	t := 0
	for _, x := range b {
		t += int(x)
	}
	return t
}

var marks []*byte

func mark(b []byte, off int) {
	marks = append(marks, (*byte)(unsafe.Pointer(uintptr(unsafe.Pointer(&b[0]))+uintptr(off))))
}

func run(rows []string) int {
	total := 0
	for i, row := range rows {
		var buf []byte
		for k := 0; k < len(row); k += 8 {
			buf = append(buf, row[k:min(k+8, len(row))]...)
		}
		mark(buf, i)
		total = total*3 + tally(buf)
	}
	return total*1000 + int(*marks[0]) + int(*marks[1])
}

func main() {
	fmt.Println(run([]string{"first line of forty characters, padded..", "next line of forty characters, padded...", "third one of forty characters, padded...", "last"}))
}
