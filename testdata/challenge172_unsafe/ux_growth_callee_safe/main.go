// ux_growth_callee_safe: the helper reads through the address it computed
// and keeps nothing.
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

func peek(b []byte, off int) int {
	return int(*(*byte)(unsafe.Pointer(uintptr(unsafe.Pointer(&b[0])) + uintptr(off))))
}

func run(rows []string) int {
	total := 0
	for i, row := range rows {
		var buf []byte
		for k := 0; k < len(row); k += 8 {
			buf = append(buf, row[k:min(k+8, len(row))]...)
		}
		total += peek(buf, i)
		total = total*3 + tally(buf)
	}
	return total
}

func main() {
	fmt.Println(run([]string{"first line of forty characters, padded..", "next line of forty characters, padded...", "third one of forty characters, padded...", "last"}))
}
