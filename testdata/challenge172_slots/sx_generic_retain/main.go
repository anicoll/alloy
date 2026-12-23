// sx_generic_retain: the accessor of the generic container returns the old
// header.
package main

import "fmt"

type keyed[K comparable] struct {
	key [2]K
	val [2][]byte
}

func (g *keyed[K]) Put(i int, k K, v []byte) {
	g.key[i] = k
	g.store(i, v)
}

func (g *keyed[K]) store(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	g.val[i] = d
}

func (g *keyed[K]) Lookup(k K) []byte {
	for i, have := range g.key {
		if have == k {
			return g.val[i]
		}
	}
	return nil
}

func main() {
	var g keyed[string]
	g.Put(1, "x", []byte("eleven"))
	got := g.Lookup("x")
	g.Put(1, "y", []byte("twelve"))
	fmt.Println(string(got), string(g.Lookup("y")), g.Lookup("x") == nil)
}
