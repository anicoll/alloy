// Two loops say that they come from one line of another file. The first copies its
// buffer. The second keeps it, and only an interface reaches it, so it has no plan.
package main

import "fmt"

type copies struct{ out []string }

type keeps struct{ out [][]byte }

func (c *copies) Run(n int) {
	for i := range n {
//line x.go:10:1
		b := make([]byte, n)
//line main.go:16
		b[0] = byte('a' + i)
		c.out = append(c.out, string(b))
	}
}

func (k *keeps) Run(n int) {
	for i := range n {
//line x.go:10:1
		b := make([]byte, n)
//line main.go:26
		b[0] = byte('a' + i)
		k.out = append(k.out, b)
	}
}

func main() {
	c, k := &copies{}, &keeps{}
	c.Run(3)
	var r interface{ Run(int) } = k
	r.Run(3)
	fmt.Printf("%q %q\n", c.out, k.out)
}
