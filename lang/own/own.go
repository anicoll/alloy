// Package own checks moves and borrows over MIR and then turns every Drop into
// nothing, a flag test, or a call to generated drop glue.
package own

import (
	"strings"

	"github.com/anicoll/alloy/lang/ast"
	"github.com/anicoll/alloy/lang/diag"
	"github.com/anicoll/alloy/lang/mir"
	"github.com/anicoll/alloy/lang/own/flow"
	"github.com/anicoll/alloy/lang/types"
)

// Check reports uses of moved or unset values and conflicts between borrows.
// It changes nothing.
func Check(p *mir.Program, d *diag.List) {
	ch := findChangers(p)
	for _, f := range p.Funcs {
		if f.Extern || len(f.Blocks) == 0 {
			continue
		}
		g := flow.NewGraph(f)
		c := &checker{f: f, g: g, d: d, seen: map[string]bool{}, changes: ch.of[f]}
		m := newMoves(f, g)
		m.solve()
		c.checkMoves(m)
		c.checkBorrows()
	}
}

type checker struct {
	f    *mir.Func
	g    *flow.Graph
	d    *diag.List
	seen map[string]bool // one report per message and position
	// changes marks the locals that may hold a closure that changes what it
	// borrowed (see changers). nil: none.
	changes []bool
}

func (c *checker) report(pos ast.Pos, msg, help string) {
	key := pos.String() + msg
	if c.seen[key] {
		return
	}
	c.seen[key] = true
	c.d.Errorf(pos, "%s", msg).Help = help
}

// placeName renders a place with source names: "s.items".
func placeName(f *mir.Func, p mir.Place) string {
	l := f.Locals[p.Local]
	if l.Name == "" {
		return "this value"
	}
	var b strings.Builder
	b.WriteString(l.Name)
	t := l.Type
	for _, j := range p.Proj {
		switch j.Kind {
		case mir.ProjField:
			u := t
			for u != nil && (u.Kind == types.Ref || u.Kind == types.Box) {
				u = u.Elem
			}
			if u != nil && u.Kind == types.Struct && j.N < len(u.Named.Fields) {
				b.WriteString("." + u.Named.Fields[j.N].Name)
			}
		case mir.ProjIndex:
			b.WriteString("[..]")
		}
		t = j.Type
	}
	return b.String()
}
