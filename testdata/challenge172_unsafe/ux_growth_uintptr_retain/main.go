// ux_growth_uintptr_retain: an address moved into the grown buffer of round
// 0 is read after the loop.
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

var kept *byte

func run(rows []string) int {
	total := 0
	for i, row := range rows {
		var buf []byte
		for k := 0; k < len(row); k += 8 {
			buf = append(buf, row[k:min(k+8, len(row))]...)
		}
		if i == 0 {
			kept = (*byte)(unsafe.Pointer(uintptr(unsafe.Pointer(&buf[0])) + 2))
		}
		total = total*3 + tally(buf)
	}
	return total*1000 + int(*kept)
}

func main() {
	fmt.Println(run([]string{"first line of forty characters, padded..", "next line of forty characters, padded...", "third one of forty characters, padded...", "last"}))
}
