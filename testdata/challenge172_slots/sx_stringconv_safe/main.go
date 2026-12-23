// sx_stringconv_safe: the string conversion copies the old value before it is
// replaced.
package main

import "fmt"

type name struct {
	part [2][]byte
}

func (n *name) Set(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	n.part[i] = d
}

func main() {
	n := &name{}
	n.Set(0, []byte("maria"))
	was := string(n.part[0])
	n.Set(0, []byte("marie"))
	fmt.Println(was, string(n.part[0]), was == string(n.part[0]))
}
