// sx_constindex_safe: one slot with a constant index, summed between
// replacements.
package main

import "fmt"

type latest struct {
	seq int
	msg [1][]byte
}

func (l *latest) Set(v []byte) {
	l.seq++
	d := make([]byte, len(v))
	copy(d, v)
	l.msg[0] = d
}

func (l *latest) First() byte { return l.msg[0][0] }

func main() {
	l := &latest{}
	for _, s := range []string{"alpha", "beta", "gamma"} {
		l.Set([]byte(s))
		fmt.Println(l.seq, l.First(), len(l.msg[0]))
	}
}
