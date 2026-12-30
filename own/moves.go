package own

import (
	"fmt"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/own/flow"
	"github.com/anicoll/alloy/types"
)

// Move paths: path l < len(Locals) is the whole local l. Higher paths are the
// places that are moved out of through projections (match payloads, box
// contents, tuple parts).
type moves struct {
	f     *mir.Func
	g     *flow.Graph
	n     int
	paths []mir.Place
	in    map[*mir.Block]*mstate
}

type mstate struct {
	uninit flow.Bits // over paths: may be moved or never set
	init   flow.Bits // over locals: may hold a value
}

func (s *mstate) clone() *mstate { return &mstate{s.uninit.Clone(), s.init.Clone()} }

func (s *mstate) merge(o *mstate) bool {
	a := s.uninit.Or(o.uninit)
	b := s.init.Or(o.init)
	return a || b
}

func newMoves(f *mir.Func, g *flow.Graph) *moves {
	m := &moves{f: f, g: g, n: len(f.Locals), in: map[*mir.Block]*mstate{}}
	for i := 0; i < m.n; i++ {
		m.paths = append(m.paths, mir.L(mir.LocalID(i)))
	}
	add := func(p mir.Place, a flow.Acc, _ *mir.Operand) {
		if a == flow.Move && len(p.Proj) > 0 && m.find(p) < 0 {
			m.paths = append(m.paths, p)
		}
	}
	for _, b := range g.Order {
		for _, s := range b.Stmts {
			flow.Stmt(s, add)
		}
	}
	return m
}

func samePlace(a, b mir.Place) bool {
	return a.Local == b.Local && len(a.Proj) == len(b.Proj) && isPrefix(a, b)
}

// isPrefix reports whether a names storage that contains b.
func isPrefix(a, b mir.Place) bool {
	if a.Local != b.Local || len(a.Proj) > len(b.Proj) {
		return false
	}
	for i, j := range a.Proj {
		k := b.Proj[i]
		if j.Kind != k.Kind || (j.Kind != mir.ProjIndex && (j.N != k.N || j.V != k.V)) {
			return false
		}
	}
	return true
}

func (m *moves) find(p mir.Place) int {
	for i := m.n; i < len(m.paths); i++ {
		if samePlace(m.paths[i], p) {
			return i
		}
	}
	return -1
}

func (m *moves) entry() *mstate {
	s := &mstate{uninit: flow.NewBits(len(m.paths)), init: flow.NewBits(m.n)}
	for i, l := range m.f.Locals {
		param := i >= 1 && i <= m.f.NParams
		if param || l.Type.Kind == types.Void {
			s.init.Set(i)
		} else {
			s.uninit.Set(i)
		}
	}
	return s
}

func (m *moves) setInit(s *mstate, p mir.Place) {
	if len(p.Proj) == 0 {
		s.uninit.Clear(int(p.Local))
		s.init.Set(int(p.Local))
	}
	for i := m.n; i < len(m.paths); i++ {
		if isPrefix(p, m.paths[i]) {
			s.uninit.Clear(i)
		}
	}
}

func (m *moves) setUninit(s *mstate, l mir.LocalID) {
	if m.f.Locals[l].Type.Kind == types.Void {
		return
	}
	s.uninit.Set(int(l))
	s.init.Clear(int(l))
	for i := m.n; i < len(m.paths); i++ {
		if m.paths[i].Local == l {
			s.uninit.Clear(i)
		}
	}
}

// access applies the effect of one access to the state.
func (m *moves) access(s *mstate, p mir.Place, a flow.Acc) {
	switch a {
	case flow.Move:
		if len(p.Proj) == 0 {
			m.setUninit(s, p.Local)
		} else {
			s.uninit.Set(m.find(p))
		}
	case flow.Write:
		m.setInit(s, p)
	case flow.Dead:
		m.setUninit(s, p.Local)
	case flow.Drop:
		if len(p.Proj) == 0 && m.f.PlaceType(p).NeedsDrop() {
			m.setUninit(s, p.Local)
		}
	}
}

func (m *moves) stmt(s *mstate, st mir.Stmt) {
	if fg, ok := st.(*mir.Forget); ok {
		m.setUninit(s, fg.Local)
		return
	}
	flow.Stmt(st, func(p mir.Place, a flow.Acc, _ *mir.Operand) { m.access(s, p, a) })
}

// emptyDrops finds the Drops of locals that hold nothing on any path to them,
// such as one that was moved. They do nothing, so they use no borrow.
func (m *moves) emptyDrops() map[*mir.Drop]bool {
	out := map[*mir.Drop]bool{}
	for _, b := range m.g.Order {
		s := m.in[b].clone()
		for _, st := range b.Stmts {
			if d, ok := st.(*mir.Drop); ok && len(d.Place.Proj) == 0 && !s.init.Has(int(d.Place.Local)) {
				out[d] = true
			}
			m.stmt(s, st)
		}
	}
	return out
}

func (m *moves) solve() {
	if len(m.g.Order) == 0 {
		return
	}
	m.in[m.g.Order[0]] = m.entry()
	for changed := true; changed; {
		changed = false
		for _, b := range m.g.Order {
			in := m.in[b]
			if in == nil {
				continue
			}
			s := in.clone()
			for _, st := range b.Stmts {
				m.stmt(s, st)
			}
			for _, n := range mir.Succs(b.Term) {
				if t := m.in[n]; t == nil {
					m.in[n] = s.clone()
					changed = true
				} else if t.merge(s) {
					changed = true
				}
			}
		}
	}
}

// bad returns the path that makes an access to p illegal, or -1.
func (m *moves) bad(s *mstate, p mir.Place, a flow.Acc) int {
	l := int(p.Local)
	if a == flow.Write && len(p.Proj) == 0 {
		return -1
	}
	if s.uninit.Has(l) {
		return l
	}
	for i := m.n; i < len(m.paths); i++ {
		if !s.uninit.Has(i) {
			continue
		}
		q := m.paths[i]
		if a == flow.Write {
			// Storing into a moved-out part is fine; storing below it is not.
			if len(q.Proj) < len(p.Proj) && isPrefix(q, p) {
				return i
			}
		} else if isPrefix(q, p) || isPrefix(p, q) {
			return i
		}
	}
	return -1
}

func (c *checker) checkMoves(m *moves) {
	for _, b := range c.g.Order {
		s := m.in[b].clone()
		var last ast.Pos
		for i := 0; i <= len(b.Stmts); i++ {
			var st mir.Stmt
			if i < len(b.Stmts) {
				st = b.Stmts[i]
				if p := flow.Pos(st); p.Line != 0 {
					last = p
				}
			}
			visit := func(p mir.Place, a flow.Acc, _ *mir.Operand) {
				if a == flow.Drop || a == flow.Dead {
					m.access(s, p, a)
					return
				}
				if a == flow.Move {
					if freesShell(c.f, st, p) {
						// lower frees an emptied box after moving its parts out.
						m.access(s, p, a)
						return
					}
					c.checkMoveOut(p, last)
				}
				if path := m.bad(s, p, a); path >= 0 && c.f.PlaceType(p).Kind != types.Void {
					c.useError(m, b, i, path, last)
					m.setInit(s, mir.L(p.Local)) // report once
				}
				m.access(s, p, a)
			}
			switch st := st.(type) {
			case nil:
				flow.Term(b.Term, visit)
				if _, ok := b.Term.(*mir.Return); ok && c.f.Locals[0].Type.Kind != types.Void {
					visit(mir.L(0), flow.Read, nil)
				}
			case *mir.Forget:
				m.stmt(s, st)
			default:
				flow.Stmt(st, visit)
			}
		}
	}
}

func freesShell(f *mir.Func, st mir.Stmt, p mir.Place) bool {
	if a, ok := st.(*mir.Assign); ok {
		if c, ok := a.X.(*mir.Cast); ok && c.To.Kind == types.RawPtr {
			return f.PlaceType(p).Kind == types.Box
		}
	}
	return false
}

// capturedIn reports whether p is inside a closure's environment.
func capturedIn(f *mir.Func, p mir.Place) bool {
	if !f.IsClosure || len(p.Proj) == 0 || p.Proj[0].Kind != mir.ProjDeref {
		return false
	}
	for _, s := range f.Blocks[0].Stmts {
		if a, ok := s.(*mir.Assign); ok && len(a.Dst.Proj) == 0 && a.Dst.Local == p.Local {
			if c, ok := a.X.(*mir.Cast); ok && c.X.Kind != mir.OpConst && int(c.X.Place.Local) == f.NParams {
				return true
			}
		}
	}
	return false
}

// checkMoveOut rejects moves that would leave a hole behind a borrow or in a
// list.
func (c *checker) checkMoveOut(p mir.Place, pos ast.Pos) {
	t := c.f.Locals[p.Local].Type
	if capturedIn(c.f, p) && c.f.PlaceType(p).NeedsDrop() {
		c.report(pos, "cannot move a captured variable out of a closure",
			"the closure may run again; use .clone() to get a copy")
		return
	}
	for _, j := range p.Proj {
		switch {
		case j.Kind == mir.ProjDeref && t.Kind == types.Ref:
			c.report(pos, fmt.Sprintf("cannot move %q out of a borrow", placeName(c.f, p)),
				"use .clone() to get your own copy")
		case j.Kind == mir.ProjIndex && t.Kind != types.Array:
			c.report(pos, fmt.Sprintf("cannot move an element out of %q", placeName(c.f, mir.Place{Local: p.Local})),
				"use .clone() for a copy, or .remove(i) or .pop() to take it out")
		}
		t = j.Type
	}
}

func (c *checker) useError(m *moves, b *mir.Block, idx, path int, pos ast.Pos) {
	p := m.paths[path]
	name := placeName(c.f, p)
	moved, loop, found := m.moveSite(b, idx, path)
	if !found {
		c.report(pos, fmt.Sprintf("%q is used before it has been given a value", name),
			"give it a value on every path before this")
		return
	}
	msg := fmt.Sprintf("use of moved value %q", name)
	where := fmt.Sprintf("it was moved on line %d", moved.Line)
	if loop {
		where += " in an earlier pass of the loop"
	}
	c.report(pos, msg, fmt.Sprintf("%s; write %s.clone() there to keep using %q", where, name, name))
}

// moveSite walks backwards from (b, idx) to a statement that moved the path.
func (m *moves) moveSite(b *mir.Block, idx, path int) (pos ast.Pos, loop, found bool) {
	p := m.paths[path]
	type at struct {
		b    *mir.Block
		n    int
		loop bool
	}
	work := []at{{b, min(idx, len(b.Stmts)), false}}
	seen := map[*mir.Block]bool{}
	for len(work) > 0 {
		w := work[0]
		work = work[1:]
		stopped := false
		for i := w.n - 1; i >= 0 && !stopped; i-- {
			hit := false
			flow.Stmt(w.b.Stmts[i], func(q mir.Place, a flow.Acc, _ *mir.Operand) {
				switch {
				case a == flow.Move && (isPrefix(q, p) || isPrefix(p, q)):
					hit = true
				case (a == flow.Write || a == flow.Dead) && isPrefix(q, p) && !hit:
					stopped = true
				}
			})
			if hit {
				return flow.Pos(w.b.Stmts[i]), w.loop || (w.b == b && i >= idx), true
			}
		}
		if stopped {
			continue
		}
		for _, q := range m.g.Preds[w.b] {
			if !seen[q] {
				seen[q] = true
				// A predecessor that is not before b in the order is a back edge.
				work = append(work, at{q, len(q.Stmts), w.loop || q.ID >= b.ID && w.b.Loop})
			}
		}
	}
	return ast.Pos{}, false, false
}
