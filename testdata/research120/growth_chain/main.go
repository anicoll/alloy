// Command growth_chain: the eight-alias retention against -growth, which declines it.
package main

import "fmt"

var sink []byte

func id(p []byte) []byte { return p }
func keep(p []byte) {
	r1 := id(p)
	r2 := id(r1)
	r3 := id(r2)
	r4 := id(r3)
	r5 := id(r4)
	r6 := id(r5)
	r7 := id(r6)
	r8 := id(r7)
	sink = r8
}
func main() {
	for i := 0; i < 3; i++ {
		var buf []byte
		buf = append(buf, byte('a'+i))
		if i == 0 {
			keep(buf)
		}
	}
	fmt.Println(string(sink))
}
