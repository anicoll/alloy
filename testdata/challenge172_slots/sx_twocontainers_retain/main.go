// sx_twocontainers_retain: the backup container receives the header of the
// primary one, which is then replaced.
package main

import "fmt"

type bank struct {
	cells [2][]byte
}

func (b *bank) Poke(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	b.cells[i] = d
}

func (b *bank) Mirror(from *bank) {
	for i := range b.cells {
		b.cells[i] = from.cells[i]
	}
}

func main() {
	hot, cold := &bank{}, &bank{}
	hot.Poke(0, []byte("aaaa"))
	hot.Poke(1, []byte("bbbb"))
	cold.Mirror(hot)
	hot.Poke(1, []byte("BB"))
	fmt.Println(string(hot.cells[1]), string(cold.cells[0]), string(cold.cells[1]))
}
