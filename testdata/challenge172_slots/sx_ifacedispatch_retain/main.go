// sx_ifacedispatch_retain: one of two implementations of visit puts; the
// walker reads its value after the dispatched call.
package main

import "fmt"

var nodes [3][]byte

func setNode(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	nodes[i] = d
}

type visitor interface{ visit(i int) }

type counting struct{ n int }

func (c *counting) visit(int) { c.n++ }

type replacing struct{}

func (replacing) visit(i int) { setNode(i, []byte("XYZ")) }

func walk(v visitor) {
	for i := 0; i < len(nodes); i++ {
		name := nodes[i]
		v.visit(i)
		fmt.Print(string(name), " ")
	}
	fmt.Println()
}

func main() {
	for i, s := range []string{"ada", "bob", "cyd"} {
		setNode(i, []byte(s))
	}
	c := &counting{}
	for _, v := range []visitor{c, replacing{}, c} {
		walk(v)
	}
	fmt.Println(c.n)
}
