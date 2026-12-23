// lx_g_unsafestring_retain: unsafe.String shares the storage, so the saved
// strings must not change.
package main

import (
	"fmt"
	"unsafe"
)

func main() {
	var out []string
	for _, w := range []string{"sun", "sea", "sky"} {
		var buf []byte
		buf = append(buf, w...)
		out = append(out, unsafe.String(&buf[0], len(buf)))
	}
	fmt.Println(out)
}
