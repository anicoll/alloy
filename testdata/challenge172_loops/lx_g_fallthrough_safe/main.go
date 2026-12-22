// lx_g_fallthrough_safe: the buffer grows in switch cases joined by
// fallthrough.
package main

import "fmt"

func main() {
	for i := range 4 {
		var buf []byte
		switch i {
		case 0, 2:
			buf = append(buf, "even-"...)
			fallthrough
		case 1:
			buf = append(buf, "tail"...)
		default:
			buf = append(buf, 'd')
		}
		fmt.Println(string(buf))
	}
}
