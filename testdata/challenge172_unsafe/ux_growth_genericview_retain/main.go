// ux_growth_genericview_retain: a generic view of the grown buffer is read
// after the loop.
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

func view[T any](b []byte, off uintptr) *T {
	return (*T)(unsafe.Pointer(uintptr(unsafe.Pointer(&b[0])) + off))
}

var kept *uint16

func run(rows []string) int {
	total := 0
	for i, row := range rows {
		var buf []byte
		for k := 0; k < len(row); k += 8 {
			buf = append(buf, row[k:min(k+8, len(row))]...)
		}
		if v := view[uint16](buf, 6); i == 0 {
			kept = v
		}
		total = total*3 + tally(buf)
	}
	return total*1000 + int(*kept&0xff)
}

func main() {
	fmt.Println(run([]string{"first line of forty characters, padded..", "next line of forty characters, padded...", "third one of forty characters, padded...", "last"}))
}
