// The directive is in copies.go and names a line of this file. The loop here has
// no plan, because only an interface reaches it.
package main

import "fmt"

type keeps struct{ out [][]byte }

func (k *keeps) Run(n int) {
	for i := range n {
		b := make([]byte, n)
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
