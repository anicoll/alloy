// lx_g_earlyreturn_safe: the buffer is returned from the round that ends the
// loop, so no later round can touch it.
package main

import "fmt"

func find(rows []string, n int) []byte {
	for _, r := range rows {
		var buf []byte
		buf = append(buf, r...)
		if len(buf) > n {
			return buf
		}
	}
	return nil
}

func main() {
	rows := []string{"a", "bcd", "efghi", "jk"}
	x, y := find(rows, 2), find(rows, 4)
	fmt.Println(string(x), string(y), find(rows, 9) == nil)
}
