// lx_g_closure_retain: the closure captures the variable itself, and every
// round has its own variable.
package main

import "fmt"

func main() {
	var show []func()
	for i := range 3 {
		var buf []byte
		for j := range 4 {
			buf = append(buf, byte('a'+4*i+j))
		}
		show = append(show, func() { fmt.Println(string(buf)) })
	}
	for _, f := range show {
		f()
	}
}
