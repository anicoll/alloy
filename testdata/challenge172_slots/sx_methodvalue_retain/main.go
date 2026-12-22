// sx_methodvalue_retain: held is the old header; the put goes through a method
// value.
package main

import "fmt"

type board struct {
	cell [4][]byte
}

func (b *board) Set(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	b.cell[i] = d
}

func apply(f func(int, []byte), words ...string) {
	for _, w := range words {
		f(2, []byte(w))
	}
}

func main() {
	var b board
	b.Set(2, []byte("knight"))
	held := b.cell[2]
	apply(b.Set, "bishop", "rook")
	fmt.Println(string(held), string(b.cell[2]))
}
