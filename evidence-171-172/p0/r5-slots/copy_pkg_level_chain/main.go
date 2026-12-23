package main

import "fmt"

type cache struct{ slots [2][]byte }
type node struct{ c *cache }

var nodes [2]node
var root = &nodes[0]

func put(dst, src []node, v []byte) {
	d := make([]byte, len(v))
	copy(dst, src)
	copy(d, v)
	root.c.slots[0] = d
}

func main() {
	nodes = [2]node{{&cache{}}, {&cache{}}}
	put(nil, nil, []byte("aaaa"))
	a := nodes[0].c
	put(nodes[:1], nodes[1:], []byte("bbbb"))
	fmt.Println(string(a.slots[0]), string(nodes[1].c.slots[0]))
}
