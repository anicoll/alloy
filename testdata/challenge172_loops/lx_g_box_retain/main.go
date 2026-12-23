// lx_g_box_retain: the buffer is boxed in an interface-valued map.
package main

import "fmt"

func main() {
	attrs := map[string]any{}
	for _, k := range []string{"aa", "bb", "cc"} {
		var buf []byte
		buf = append(buf, k...)
		buf = append(buf, '=')
		attrs[k] = buf
	}
	fmt.Printf("%s %s %s\n", attrs["aa"], attrs["bb"], attrs["cc"])
}
