// Command growth_key: the pointer map key retention against -growth, which declines it.
package main

import "fmt"

var m = map[*byte]int{}

func remember(b []byte) { m[&b[0]] = 1 }
func main() {
	for i := 0; i < 3; i++ {
		var buf []byte
		buf = append(buf, byte('a'+i), 1, 2, 3, 4, 5, 6, 7, 8, 9, 1, 2, 3, 4, 5, 6, 7, 8, 9, 1, 2, 3, 4, 5, 6, 7, 8, 9, 1, 2, 3, 4, 5, 6, 7, 8, 9)
		remember(buf)
	}
	fmt.Println(len(m))
}
