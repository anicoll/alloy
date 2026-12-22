// ux_growth_carried_retain: a local pointer to the last byte of a round is
// read after the next round has grown its buffer.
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

func run(rows []string) int {
	total := 0
	var last *byte
	for _, row := range rows {
		var buf []byte
		for k := 0; k < len(row); k += 8 {
			buf = append(buf, row[k:min(k+8, len(row))]...)
		}
		if last != nil {
			total += 5 * int(*last)
		}
		last = (*byte)(unsafe.Pointer(uintptr(unsafe.Pointer(&buf[0])) + uintptr(len(buf)/2)))
		total = total*3 + tally(buf)
	}
	return total + int(*last)
}

func main() {
	fmt.Println(run([]string{"first line of forty characters, padded..", "next line of forty characters, padded...", "third one of forty characters, padded...", "last"}))
}
