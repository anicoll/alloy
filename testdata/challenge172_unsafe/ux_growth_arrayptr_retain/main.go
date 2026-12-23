// ux_growth_arrayptr_retain: the slice becomes a pointer to an array, which
// is moved four bytes on and kept.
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

var quad *[4]byte

func run(rows []string) int {
	total := 0
	for i, row := range rows {
		var buf []byte
		for k := 0; k < len(row); k += 8 {
			buf = append(buf, row[k:min(k+8, len(row))]...)
		}
		if i == 0 {
			head := (*[4]byte)(buf)
			quad = (*[4]byte)(unsafe.Pointer(uintptr(unsafe.Pointer(head)) + unsafe.Sizeof(*head)))
		}
		total = total*3 + tally(buf)
	}
	return total*1000 + tally(quad[:])
}

func main() {
	fmt.Println(run([]string{"first line of forty characters, padded..", "next line of forty characters, padded...", "third one of forty characters, padded...", "last"}))
}
