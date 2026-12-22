// lx_g_escape_safe: a three-clause loop with several bytes per append, read
// back by index.
package main

import "fmt"

func main() {
	rows := []string{"a<b", "<<>>", "plain text here", ">"}
	t := 0
	for i := 0; i < len(rows); i++ {
		var buf []byte
		for _, c := range []byte(rows[i]) {
			if c == '<' || c == '>' {
				buf = append(buf, '\\', 'x', c+1)
			} else {
				buf = append(buf, c)
			}
		}
		for j := range buf {
			t = (t*31 + int(buf[j])) % 1000003
		}
		t += len(buf)
	}
	fmt.Println(t)
}
