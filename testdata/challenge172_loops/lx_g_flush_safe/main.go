// lx_g_flush_safe: the bytes are copied into an outer accumulator by a spread
// append.
package main

import "fmt"

func main() {
	var all []byte
	for _, w := range []string{"ab", "cde", "", "f"} {
		var buf []byte
		buf = append(buf, '(')
		buf = append(buf, w...)
		buf = append(buf, ')')
		all = append(all, buf...)
	}
	fmt.Println(string(all))
}
