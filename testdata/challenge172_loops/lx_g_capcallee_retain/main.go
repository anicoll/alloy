// lx_g_capcallee_retain: a callee reslices the buffer to its capacity, where a
// fresh one holds zeros.
package main

import "fmt"

func spare(b []byte) int {
	t := 0
	for _, x := range b[len(b):cap(b)] {
		t += int(x)
	}
	return t
}

func main() {
	rows := []string{"zzzzzzzzzzzz", "ab", "zzzz"}
	for _, r := range rows {
		var buf []byte
		buf = append(buf, r...)
		fmt.Println(len(buf), spare(buf))
	}
}
