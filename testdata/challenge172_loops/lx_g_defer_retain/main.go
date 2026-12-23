// lx_g_defer_retain: the deferred calls receive the buffers as arguments and
// read them when the function returns.
package main

import (
	"bytes"
	"fmt"
)

func emit(rows []string) {
	for _, r := range rows {
		var buf []byte
		buf = append(buf, '[')
		buf = append(buf, r...)
		buf = append(buf, ']')
		defer fmt.Println(bytes.ToUpper(buf[:0]), len(buf))
		defer show(buf)
	}
}

func show(b []byte) { fmt.Println(string(b)) }

func main() { emit([]string{"x", "yy", "z"}) }
