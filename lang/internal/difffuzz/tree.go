// Command difffuzz finds miscompiles. It generates random programs as one tree,
// prints every program both as Alloy and as Go, and compares what Alloy -O0,
// Alloy -O3 and Go print and how they exit.
package main

import (
	"fmt"
	"strings"
)

// Node is a piece of a program in both languages. In a template $0..$9 stand
// for the kids. A block holds statements, which the shrinker may delete.
type Node struct {
	A, G  string
	Kids  []*Node
	Stmts []*Node
	Block bool
	lit   bool // an untyped constant in both languages
}

func n(a, g string, kids ...*Node) *Node { return &Node{A: a, G: g, Kids: kids} }

// s is the same text in both languages.
func s(t string, kids ...*Node) *Node { return n(t, t, kids...) }

func sf(format string, a ...any) *Node { return s(fmt.Sprintf(format, a...)) }

func block(stmts ...*Node) *Node { return &Node{Block: true, Stmts: stmts} }

func (x *Node) add(stmts ...*Node) { x.Stmts = append(x.Stmts, stmts...) }

func (x *Node) print(b *strings.Builder, gol bool) {
	if x.Block {
		for _, st := range x.Stmts {
			st.print(b, gol)
			b.WriteByte('\n')
		}
		return
	}
	t := x.A
	if gol {
		t = x.G
	}
	for i := 0; i < len(t); i++ {
		if t[i] == '$' && i+1 < len(t) && t[i+1] >= '0' && t[i+1] <= '9' {
			x.Kids[t[i+1]-'0'].print(b, gol)
			i++
			continue
		}
		b.WriteByte(t[i])
	}
}

func (x *Node) render(gol bool) string {
	var b strings.Builder
	x.print(&b, gol)
	return b.String()
}

// join makes a node of kids separated by sep.
func join(sep string, kids []*Node) *Node {
	if len(kids) == 0 {
		return s("")
	}
	x := kids[0]
	for _, k := range kids[1:] {
		x = s("$0"+sep+"$1", x, k)
	}
	return x
}
