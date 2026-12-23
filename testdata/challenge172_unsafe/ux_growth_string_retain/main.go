// ux_growth_string_retain: a string made over moved storage shares the
// bytes of round 0.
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

var title string

func run(rows []string) int {
	total := 0
	for i, row := range rows {
		var buf []byte
		for k := 0; k < len(row); k += 8 {
			buf = append(buf, row[k:min(k+8, len(row))]...)
		}
		if i == 0 {
			title = unsafe.String((*byte)(unsafe.Pointer(uintptr(unsafe.Pointer(unsafe.SliceData(buf)))+6)), 4)
		}
		total = total*3 + tally(buf)
	}
	fmt.Println(title)
	return total
}

func main() {
	fmt.Println(run([]string{"first line of forty characters, padded..", "next line of forty characters, padded...", "third one of forty characters, padded...", "last"}))
}
