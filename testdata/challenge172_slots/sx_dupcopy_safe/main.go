// sx_dupcopy_safe: the second slot gets its own copy of the first.
package main

import "fmt"

type regs struct {
	r [3][]byte
}

func (m *regs) load(i int, v []byte) {
	d := make([]byte, len(v))
	copy(d, v)
	m.r[i] = d
}

func (m *regs) mov(dst, src int) { m.load(dst, m.r[src]) }

func main() {
	m := &regs{}
	m.load(0, []byte("1234"))
	m.mov(2, 0)
	m.load(0, []byte("9"))
	m.mov(1, 2)
	fmt.Println(string(m.r[0]), string(m.r[1]), string(m.r[2]))
}
