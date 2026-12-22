// Command typed_chain: a callee retains the record through eight call-result aliases
// (ARCH-008, -typed).
package main

import "fmt"

type rec struct {
	n    int
	next *rec
}

var sink *rec

func id(p *rec) *rec { return p }
func keep(p *rec) {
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
		p := &rec{}
		p.n = i + 1
		if i == 0 {
			keep(p)
		}
	}
	fmt.Println(sink.n)
}
