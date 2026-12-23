// sx_bytesmap_retain: bytes.Map reads the old value byte by byte while its
// mapping function replaces the slot.
package main

import (
	"bytes"
	"fmt"
)

type doc struct {
	para [2][]byte
}

func (p *doc) Edit(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	p.para[i] = d
}

func main() {
	p := &doc{}
	p.Edit(0, []byte("lowercase"))
	out := bytes.Map(func(r rune) rune {
		if r == 'l' {
			p.Edit(0, []byte("________"))
		}
		return r - 'a' + 'A'
	}, p.para[0])
	fmt.Println(string(out), string(p.para[0]))
}
