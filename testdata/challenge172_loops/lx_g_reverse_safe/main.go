// lx_g_reverse_safe: bytes are appended one at a time and the result leaves
// only as a string.
package main

import "fmt"

func reverse(rows []string) {
	for _, r := range rows {
		var buf []byte
		for i := len(r) - 1; i >= 0; i-- {
			buf = append(buf, r[i])
		}
		fmt.Println(string(buf), len(buf))
	}
}

func main() {
	reverse([]string{"a row with quite a few characters in it, more than 32", "short", "", "another row that is longer than the last"})
}
