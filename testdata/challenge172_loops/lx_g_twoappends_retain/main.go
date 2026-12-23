// lx_g_twoappends_retain: two appends to one full header must move to separate
// storage, but spare capacity would make them share it.
package main

import "fmt"

func main() {
	rows := []string{"a long first row that leaves plenty of room", "12345678"}
	for _, r := range rows {
		var buf []byte
		buf = append(buf, r...)
		if len(r) > 8 {
			continue
		}
		x := append(buf, 'x')
		y := append(buf, 'y')
		fmt.Println(string(x), string(y))
	}
}
