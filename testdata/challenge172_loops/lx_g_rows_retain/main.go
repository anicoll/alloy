// lx_g_rows_retain: every grown buffer is appended to a table read after the
// loop.
package main

import "fmt"

func main() {
	words := []string{"red", "blue", "tan"}
	var rows [][]byte
	for _, w := range words {
		var buf []byte
		buf = append(buf, w...)
		buf = append(buf, '!')
		rows = append(rows, buf)
	}
	fmt.Printf("%s\n", rows)
}
