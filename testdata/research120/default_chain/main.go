// Command default_chain: a callee retains the buffer through eight call-result aliases
// (ARCH-008, default byte-buffer reuse).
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
	n := 64
	for i := 0; i < 3; i++ {
		b := make([]byte, n)
		b[0] = byte('a' + i)
		if i == 0 {
			keep(b)
		}
	}
	fmt.Println(string(sink[:1]))
}
