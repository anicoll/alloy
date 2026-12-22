package main

import "fmt"

type cache struct{ slots [2][]byte }
type node struct{ c *cache }

func (n *node) put(nodes, spare []node, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	copy(nodes, spare)
	n.c.slots[0] = d
}

func main() {
	a, b := &cache{}, &cache{}
	nodes := []node{{a}}
	n := &nodes[0]
	n.put(nil, nil, []byte("aaaa"))
	n.put(nodes, []node{{b}}, []byte("bbbb"))
	fmt.Println(string(a.slots[0]), string(b.slots[0]))
}
