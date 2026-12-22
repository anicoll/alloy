// lx_g_helpergrow_safe: a helper appends and returns the header, and the
// result dies with the round.
package main

import "fmt"

func quote(dst []byte, s string) []byte {
	dst = append(dst, '"')
	dst = append(dst, s...)
	return append(dst, '"')
}

func main() {
	for _, r := range [][]string{{"a", "bb"}, {"ccc"}, {}, {"d", "e", "f"}} {
		var buf []byte
		for _, s := range r {
			buf = quote(buf, s)
		}
		fmt.Println(string(buf), len(buf))
	}
}
