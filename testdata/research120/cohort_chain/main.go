// Command cohort_chain: two sibling buffers, one retained through eight call-result
// aliases (ARCH-008, -regions).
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
func cohort(rounds int) {
	for r := 0; r < rounds; r++ {
		n := 16 + r - r
		a := make([]byte, n)
		b := make([]byte, n+3)
		a[0] = byte('a' + r)
		b[0] = 1
		if r == 0 {
			keep(a)
		}
	}
}
func main() { cohort(3); fmt.Println(string(sink[:1])) }
