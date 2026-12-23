// lx_g_selfspread_safe: append of a buffer to itself reads the old contents
// before any of them can be overwritten.
package main

import "fmt"

func main() {
	for _, w := range []string{"abcdefghijk", "xy", "pqr"} {
		var buf []byte
		buf = append(buf, w...)
		buf = append(buf, buf...)
		buf = append(buf, buf[1:3]...)
		fmt.Println(string(buf))
	}
}
