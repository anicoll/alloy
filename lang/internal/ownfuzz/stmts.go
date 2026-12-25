package main

import (
	"fmt"
	"slices"
)

type stmt struct {
	nests bool
	gen   func(g *G) action
}

var stmts []stmt

func flat(f func(g *G) action)    { stmts = append(stmts, stmt{false, f}) }
func nesting(f func(g *G) action) { stmts = append(stmts, stmt{true, f}) }

func (g *G) anyKind() kind { return kind(g.r.Intn(int(nKinds))) }

func (g *G) anyVar(n need, ok func(*Var) bool) *Var {
	var c []*Var
	for _, v := range g.vars {
		if v.allows(n, g.loopBase) && (ok == nil || ok(v)) {
			c = append(c, v)
		}
	}
	if len(c) == 0 {
		return nil
	}
	return c[g.r.Intn(len(c))]
}

// take empties a variable that was moved from.
func (m *machine) take(v *Var) any {
	x := m.env[v]
	m.env[v] = nil
	return x
}

func vec(m *machine, v *Var) []int { return m.env[v].([]int) }

// push appends while the list is short, as push_int does.
func push(x []int, n int) []int {
	if len(x) < 10 {
		return append(x, n)
	}
	return x
}

func init() {
	flat(func(g *G) action { return g.fresh(g.anyKind()) })
	flat(func(g *G) action { return g.fresh(kVec) })
	flat(func(g *G) action { return g.fresh(kRec) })

	// Look.
	flat(func(g *G) action {
		if v := g.anyVar(read, nil); v != nil {
			return g.printVar(v)
		}
		return nil
	})
	// Clone.
	flat(func(g *G) action {
		v := g.anyVar(read, func(v *Var) bool { return v.k != kNoisy && v.k != kBag && v.k != kFns })
		if v == nil {
			return nil
		}
		nm := g.name("v")
		g.emit("%s := %s.clone()", nm, v.name)
		w := g.declare(v.k, nm)
		return func(m *machine) { m.env[w] = clone(m.env[v]) }
	})
	// Move to a new name.
	flat(func(g *G) action {
		v := g.anyVar(move, nil)
		if v == nil {
			return nil
		}
		nm := g.name("v")
		g.emit("%s := %s", nm, v.name)
		v.moved = true
		w := g.declare(v.k, nm)
		return func(m *machine) { m.env[w] = m.take(v) }
	})
	// Assign again, to a live or a moved one.
	flat(func(g *G) action {
		var c []*Var
		for _, v := range g.vars {
			if !v.ro && v.frozen == 0 && v.locked == 0 {
				c = append(c, v)
			}
		}
		if len(c) == 0 {
			return nil
		}
		v := c[g.r.Intn(len(c))]
		code, f := g.literal(v.k)
		g.emit("%s = %s", v.name, code)
		v.moved = false
		return func(m *machine) { m.env[v] = f(m) }
	})
	// Assign by move.
	flat(func(g *G) action {
		v := g.anyVar(move, nil)
		if v == nil {
			return nil
		}
		w := g.pick(v.k, write, v)
		if w == nil {
			return nil
		}
		g.emit("%s = %s", w.name, v.name)
		v.moved = true
		return func(m *machine) { m.env[w] = m.take(v) }
	})
	// Give away for good.
	flat(func(g *G) action {
		v := g.anyVar(move, nil)
		if v == nil {
			return nil
		}
		g.emit("fmt.Println(\"gave\", consume%d(%s))", v.k, v.name)
		v.moved = true
		return func(m *machine) { m.println("gave", show(m.take(v))) }
	})
	// Through a function and back.
	flat(func(g *G) action {
		v := g.anyVar(move, nil)
		if v == nil {
			return nil
		}
		nm := g.name("v")
		g.emit("%s := through%d(%s)", nm, v.k, v.name)
		v.moved = true
		w := g.declare(v.k, nm)
		return func(m *machine) { m.env[w] = m.take(v) }
	})

	// Vectors changed in place.
	flat(func(g *G) action {
		v := g.pick(kVec, write)
		if v == nil {
			return nil
		}
		n := g.r.Intn(9)
		g.emit("push_int(%s, %d)", v.name, n)
		return func(m *machine) { m.env[v] = push(vec(m, v), n) }
	})
	flat(func(g *G) action {
		v := g.pick(kVec, write)
		if v == nil {
			return nil
		}
		g.emit("if Some(x) := %s.pop() {\nfmt.Println(\"pop\", x)\n}", v.name)
		return func(m *machine) {
			if x := vec(m, v); len(x) > 0 {
				m.println("pop", x[len(x)-1])
				m.env[v] = x[:len(x)-1]
			}
		}
	})
	flat(func(g *G) action {
		a := g.pick(kVec, write)
		if a == nil {
			return nil
		}
		b := g.pick(kVec, write, a)
		if b == nil {
			return nil
		}
		g.emit("swap_vecs(%s, %s)", a.name, b.name)
		return func(m *machine) { m.env[a], m.env[b] = m.env[b], m.env[a] }
	})

	// Lists of lists: push, pop, replace, borrow an element, range.
	flat(func(g *G) action {
		n := g.pick(kNest, write)
		v := g.pick(kVec, move)
		if n == nil || v == nil {
			return nil
		}
		g.emit("if len(%s) < 6 {\n%s.append(%s)\n} else {\nfmt.Println(\"full\", consume%d(%s))\n}", n.name, n.name, v.name, kVec, v.name)
		v.moved = true
		return func(m *machine) {
			x := m.take(v).([]int)
			if y := m.env[n].([][]int); len(y) < 6 {
				m.env[n] = append(y, x)
			} else {
				m.println("full", show(x))
			}
		}
	})
	flat(func(g *G) action {
		n := g.pick(kNest, write)
		if n == nil {
			return nil
		}
		nm := g.name("v")
		g.emit("%s := %s.pop().or([]int{})", nm, n.name)
		w := g.declare(kVec, nm)
		return func(m *machine) {
			y := m.env[n].([][]int)
			if len(y) == 0 {
				m.env[w] = []int{}
				return
			}
			m.env[w], m.env[n] = y[len(y)-1], y[:len(y)-1]
		}
	})
	flat(func(g *G) action {
		n := g.pick(kNest, write)
		v := g.pick(kVec, move)
		if n == nil || v == nil {
			return nil
		}
		nm, i := g.name("v"), g.r.Intn(4)
		g.emit("%s := []int{}\nif len(%s) > 0 {\n%s = replace(%s[%d %% len(%s)], %s)\n}", nm, n.name, nm, n.name, i, n.name, v.name)
		// The value is only moved when the list has something in it.
		v.moved = true
		w := g.declare(kVec, nm)
		return func(m *machine) {
			x := m.take(v).([]int)
			y := m.env[n].([][]int)
			m.env[w] = []int{}
			if len(y) > 0 {
				m.env[w], y[i%len(y)] = y[i%len(y)], x
			}
		}
	})
	flat(func(g *G) action {
		n := g.pick(kNest, write)
		if n == nil {
			return nil
		}
		i, j := g.r.Intn(5), g.r.Intn(5)
		g.emit("if len(%s) > 0 {\nswap(%s, %d %% len(%s), %d %% len(%s))\n}", n.name, n.name, i, n.name, j, n.name)
		return func(m *machine) {
			if y := m.env[n].([][]int); len(y) > 0 {
				a, b := i%len(y), j%len(y)
				y[a], y[b] = y[b], y[a]
			}
		}
	})
	// A borrowed element, used while its list may only be read.
	nesting(func(g *G) action {
		n := g.pick(kNest, read)
		if n == nil {
			return nil
		}
		i := g.r.Intn(4)
		return g.region(func() []action {
			done := freeze(n)
			defer done()
			g.emit("if len(%s) > 0 {", n.name)
			nm := g.name("e")
			g.emit("%s := %s[%d %% len(%s)]", nm, n.name, i, n.name)
			e := g.declare(kVec, nm)
			e.ro = true
			body := g.block(g.count())
			last := g.printVar(e)
			g.emit("}")
			return []action{func(m *machine) {
				if y := m.env[n].([][]int); len(y) > 0 {
					m.env[e] = y[i%len(y)]
					body(m)
					last(m)
				}
			}}
		})
	})
	nesting(func(g *G) action {
		n := g.pick(kNest, read)
		if n == nil {
			return nil
		}
		done := freeze(n)
		defer done()
		nm := g.name("e")
		g.emit("for _, %s := range %s {", nm, n.name)
		base := g.loopBase
		g.loopBase = g.depth + 1
		g.depth++
		e := g.declare(kVec, nm)
		e.ro = true
		body := g.block(g.count())
		last := g.printVar(e)
		g.vars = g.vars[:len(g.vars)-1]
		g.depth--
		g.loopBase = base
		g.emit("}")
		return func(m *machine) {
			for _, x := range m.env[n].([][]int) {
				m.env[e] = x
				body(m)
				last(m)
			}
		}
	})

	// A function that returns one of two borrows.
	nesting(func(g *G) action {
		a := g.pick(kVec, read)
		if a == nil {
			return nil
		}
		b := g.pick(kVec, read, a)
		if b == nil {
			return nil
		}
		return g.region(func() []action {
			done := freeze(a, b)
			defer done()
			nm := g.name("p")
			g.emit("%s := pick_vec(%s, %s, len(%s) > len(%s))", nm, a.name, b.name, a.name, b.name)
			p := g.declare(kVec, nm)
			p.ro = true
			body := g.block(g.count())
			last := g.printVar(p)
			return []action{func(m *machine) {
				if len(vec(m, a)) > len(vec(m, b)) {
					m.env[p] = m.env[a]
				} else {
					m.env[p] = m.env[b]
				}
				body(m)
				last(m)
			}}
		})
	})

	// Borrows moved about by replace, swap, take and plain assignment.
	nesting(func(g *G) action {
		a := g.pick(kVec, read)
		if a == nil {
			return nil
		}
		b := g.pick(kVec, read, a)
		if b == nil {
			return nil
		}
		return g.region(func() []action {
			defer freeze(a, b)()
			o, p := g.name("o"), g.name("o")
			g.emit("%s := Some(pick_vec(%s, %s, true))", o, a.name, b.name)
			g.emit("%s := Some(pick_vec(%s, %s, false))", p, a.name, b.name)
			// Which variable each of the two options borrows from.
			x, y := a, b
			var steps []action
			for k := 1 + g.r.Intn(4); k > 0; k-- {
				switch g.r.Intn(5) {
				case 0:
					g.emit("swap(%s, %s)", o, p)
					x, y = y, x
				case 1:
					g.emit("%s = replace(%s, %s)", p, o, p)
					x, y = y, x
				case 2:
					g.emit("_ = replace(%s, Some(pick_vec(%s, %s, false)))", o, a.name, b.name)
					x = b
				case 3:
					g.emit("%s = %s", o, p)
					x = y
				default:
					steps = append(steps, g.block(g.count()))
				}
			}
			q := g.name("q")
			g.emit("%s := [2]Option[&[]int]{%s, None}", q, o)
			g.emit("swap(%s, 0, 1)", q)
			g.emit("fmt.Println(\"%s\", view(%s[0]), view(%s[1]), view(%s))", o, q, q, p)
			return append(steps, func(m *machine) {
				m.println(o, -1, show(m.env[x]), show(m.env[y]))
			})
		})
	})

	// A closure that reads what it borrowed.
	nesting(func(g *G) action {
		a := g.anyVar(read, func(v *Var) bool { return v.k != kNoisy && v.k != kBag })
		if a == nil {
			return nil
		}
		return g.region(func() []action {
			done := freeze(a)
			defer done()
			f := g.name("f")
			g.emit("%s := func() int {\nreturn show%d(%s)\n}", f, a.k, a.name)
			body := g.block(g.count())
			g.emit("fmt.Println(\"%s\", %s(), apply(%s))", f, f, f)
			return []action{body, func(m *machine) { x := show(m.env[a]); m.println(f, x, x) }}
		})
	})
	// A closure that changes what it borrowed.
	nesting(func(g *G) action {
		a := g.pick(kVec, write)
		if a == nil {
			return nil
		}
		return g.region(func() []action {
			done := lock(a)
			defer done()
			f, n := g.name("f"), g.r.Intn(9)
			g.emit("%s := func() {\npush_int(%s, %d)\n}", f, a.name, n)
			call := func() action {
				g.emit("%s()", f)
				return func(m *machine) { m.env[a] = push(vec(m, a), n) }
			}
			list := []action{call(), g.block(g.count()), call()}
			return list
		})
	})
	// Owning closures, kept in a list.
	flat(func(g *G) action {
		fs := g.pick(kFns, write)
		v := g.pick(kVec, move)
		if fs == nil || v == nil {
			return nil
		}
		w := g.pick(kVec, move, v)
		more := ""
		if w != nil && g.pct(50) {
			more = " + sum(" + w.name + ")"
			w.moved = true
		} else {
			w = nil
		}
		f := g.name("f")
		g.emit("%s := own func() int {\nif len(%s) < 12 {\n%s.append(len(%s))\n}\nreturn sum(%s)%s\n}", f, v.name, v.name, v.name, v.name, more)
		g.emit("if len(%s) < 5 {\n%s.append(%s)\n} else {\nfmt.Println(\"%s\", %s())\n}", fs.name, fs.name, f, f, f)
		v.moved = true
		return func(m *machine) {
			c := &clo{held: m.take(v).([]int)}
			if w != nil {
				c.more = m.take(w).([]int)
			}
			if l := m.env[fs].([]*clo); len(l) < 5 {
				m.env[fs] = append(l, c)
			} else {
				m.println(f, c.call())
			}
		}
	})
	flat(func(g *G) action {
		fs := g.pick(kFns, read)
		if fs == nil {
			return nil
		}
		i := g.r.Intn(5)
		g.emit("if len(%s) > 0 {\nfmt.Println(\"call\", %s[%d %% len(%s)]())\n}", fs.name, fs.name, i, fs.name)
		return func(m *machine) {
			if l := m.env[fs].([]*clo); len(l) > 0 {
				m.println("call", l[i%len(l)].call())
			}
		}
	})
	flat(func(g *G) action {
		fs := g.pick(kFns, write)
		if fs == nil {
			return nil
		}
		g.emit("if Some(f) := %s.pop() {\nfmt.Println(\"popped\", f(), apply(f))\n}", fs.name)
		return func(m *machine) {
			if l := m.env[fs].([]*clo); len(l) > 0 {
				c := l[len(l)-1]
				x := c.call()
				m.println("popped", x, c.call())
				m.env[fs] = l[:len(l)-1]
			}
		}
	})

	// Maps.
	flat(func(g *G) action {
		mp := g.pick(kMap, write)
		v := g.pick(kVec, move)
		if mp == nil || v == nil {
			return nil
		}
		k := []string{"a", "b", "c"}[g.r.Intn(3)]
		g.emit("%s[%q] = %s", mp.name, k, v.name)
		v.moved = true
		return func(m *machine) { m.env[mp].(map[string][]int)[k] = m.take(v).([]int) }
	})
	flat(func(g *G) action {
		mp := g.pick(kMap, write)
		if mp == nil {
			return nil
		}
		k, n, nm := []string{"a", "b", "c"}[g.r.Intn(3)], g.r.Intn(9), g.name("v")
		if g.pct(50) {
			g.emit("%s[%q].append(%d)", mp.name, k, n)
			return func(m *machine) {
				x := m.env[mp].(map[string][]int)
				x[k] = append(x[k], n)
			}
		}
		g.emit("%s := %s.remove(%q).or([]int{%d})", nm, mp.name, k, n)
		w := g.declare(kVec, nm)
		return func(m *machine) {
			x := m.env[mp].(map[string][]int)
			if y, ok := x[k]; ok {
				m.env[w] = y
				delete(x, k)
			} else {
				m.env[w] = []int{n}
			}
		}
	})
	nesting(func(g *G) action {
		mp := g.pick(kMap, read)
		if mp == nil {
			return nil
		}
		k := []string{"a", "b", "c"}[g.r.Intn(3)]
		done := freeze(mp)
		defer done()
		nm := g.name("e")
		g.emit("if Some(%s) := %s[%q] {", nm, mp.name, k)
		g.depth++
		e := g.declare(kVec, nm)
		e.ro = true
		body := g.block(g.count())
		last := g.printVar(e)
		g.vars = g.vars[:len(g.vars)-1]
		g.depth--
		g.emit("}")
		return func(m *machine) {
			if y, ok := m.env[mp].(map[string][]int)[k]; ok {
				m.env[e] = y
				body(m)
				last(m)
			}
		}
	})

	// Option.
	flat(func(g *G) action {
		o := g.pick(kOpt, write)
		if o == nil {
			return nil
		}
		nm := g.name("v")
		g.emit("%s := %s.take().or([]int{7})", nm, o.name)
		w := g.declare(kVec, nm)
		return func(m *machine) {
			p := m.env[o].(*[]int)
			if p == nil {
				m.env[w] = []int{7}
				return
			}
			m.env[w], m.env[o] = *p, (*[]int)(nil)
		}
	})

	// Noisy values: in bags, replaced, removed.
	flat(func(g *G) action {
		b := g.pick(kBag, write)
		v := g.pick(kNoisy, move)
		if b == nil || v == nil {
			return nil
		}
		g.emit("%s.append(%s)", b.name, v.name)
		v.moved = true
		return func(m *machine) { m.env[b] = append(m.env[b].([]*noisy), m.take(v).(*noisy)) }
	})
	flat(func(g *G) action {
		b := g.pick(kBag, write)
		if b == nil {
			return nil
		}
		i := g.r.Intn(4)
		g.emit("if len(%s) > 0 {\nfmt.Println(\"out\", consume%d(%s.remove(%d %% len(%s))))\n}", b.name, kNoisy, b.name, i, b.name)
		return func(m *machine) {
			if x := m.env[b].([]*noisy); len(x) > 0 {
				j := i % len(x)
				m.println("out", show(x[j]))
				m.env[b] = slices.Delete(x, j, j+1)
			}
		}
	})
	flat(func(g *G) action {
		b := g.pick(kBag, write)
		v := g.pick(kNoisy, move)
		if b == nil || v == nil {
			return nil
		}
		nm, i := g.name("v"), g.r.Intn(4)
		g.emit("if len(%s) > 0 {\n%s := replace(%s[%d %% len(%s)], %s)\nfmt.Println(\"was\", %s.id)\n} else {\n%s.append(%s)\n}", b.name, nm, b.name, i, b.name, v.name, nm, b.name, v.name)
		v.moved = true
		return func(m *machine) {
			y := m.take(v).(*noisy)
			if x := m.env[b].([]*noisy); len(x) > 0 {
				j := i % len(x)
				m.println("was", x[j].id)
				x[j] = y
			} else {
				m.env[b] = append(x, y)
			}
		}
	})

	// Records: a field borrowed, changed and moved out.
	flat(func(g *G) action {
		r := g.pick(kRec, write)
		if r == nil {
			return nil
		}
		n := g.r.Intn(9)
		g.emit("push_int(%s.vals, %d)", r.name, n)
		return func(m *machine) {
			x := m.env[r].(rec)
			x.vals = push(x.vals, n)
			m.env[r] = x
		}
	})
	flat(func(g *G) action {
		r := g.pick(kRec, move)
		if r == nil {
			return nil
		}
		nm := g.name("v")
		g.emit("%s := move(%s.vals)", nm, r.name)
		r.moved = true
		w := g.declare(kVec, nm)
		return func(m *machine) { m.env[w] = m.take(r).(rec).vals }
	})
	flat(func(g *G) action {
		r := g.pick(kRec, move)
		rs := g.pick(kRecs, write)
		if r == nil || rs == nil {
			return nil
		}
		g.emit("if len(%s) < 5 {\n%s.append(%s)\n}", rs.name, rs.name, r.name)
		r.moved = true
		return func(m *machine) {
			x := m.take(r).(rec)
			if y := m.env[rs].([]rec); len(y) < 5 {
				m.env[rs] = append(y, x)
			}
		}
	})

	// Enums: matched by borrow and by move.
	nesting(func(g *G) action {
		e := g.pick(kEnum, read)
		if e == nil {
			return nil
		}
		done := freeze(e)
		defer done()
		return g.match(e, e.name, true)
	})
	nesting(func(g *G) action {
		e := g.pick(kEnum, move)
		if e == nil {
			return nil
		}
		e.moved = true
		return g.match(e, "move("+e.name+")", false)
	})

	// Branches and loops.
	nesting(func(g *G) action {
		v := g.pick(kVec, read)
		if v == nil {
			return nil
		}
		g.emit("if len(%s) %% 2 == 0 {", v.name)
		before := make([]bool, len(g.vars))
		for i, x := range g.vars {
			before[i] = x.moved
		}
		yes := g.block(g.count())
		after := make([]bool, len(before))
		for i := range before {
			after[i], g.vars[i].moved = g.vars[i].moved, before[i]
		}
		g.emit("} else {")
		no := g.block(g.count())
		for i := range before {
			g.vars[i].moved = g.vars[i].moved || after[i]
		}
		g.emit("}")
		return func(m *machine) {
			if len(vec(m, v))%2 == 0 {
				yes(m)
			} else {
				no(m)
			}
		}
	})
	nesting(func(g *G) action {
		if g.depth > 2 {
			return nil
		}
		n, i := 2+g.r.Intn(3), g.name("i")
		g.emit("for %s := range %d {", i, n)
		base := g.loopBase
		g.loopBase = g.depth + 1
		g.emit("_ = %s", i)
		body := g.block(g.count() + 1)
		g.loopBase = base
		stop := -1
		if g.pct(30) {
			stop = g.r.Intn(n)
			g.emit("if %s == %d {\nbreak\n}", i, stop)
		}
		g.emit("}")
		return func(m *machine) {
			for k := range n {
				body(m)
				if k == stop || m.steps > 20000 {
					break
				}
				m.steps++
			}
		}
	})

	tasks()
}

// match takes an enum apart; subject is what is written after "match".
func (g *G) match(e *Var, subject string, borrowed bool) action {
	arm := func(k kind) (*Var, action, action) {
		g.depth++
		nm := g.name("x")
		at := len(g.lines) - 1
		x := g.declare(k, nm)
		x.ro = borrowed
		// The pattern goes on the line held for it.
		pat := "A"
		if k == kRec {
			pat = "B"
		}
		g.lines[at] = fmt.Sprintf("%s(%s) => {", pat, nm)
		body := g.block(g.count())
		var last action = func(*machine) {}
		if x.allows(read, 0) {
			last = g.printVar(x)
		}
		g.vars = g.vars[:len(g.vars)-1]
		g.depth--
		g.emit("}")
		return x, body, last
	}
	g.emit("match %s {", subject)
	// Both arms may move; each starts from the same state.
	before := make([]bool, len(g.vars))
	for i, x := range g.vars {
		before[i] = x.moved
	}
	g.emit("")
	a, abody, alast := arm(kVec)
	after := make([]bool, len(before))
	for i := range before {
		after[i], g.vars[i].moved = g.vars[i].moved, before[i]
	}
	g.emit("")
	b, bbody, blast := arm(kRec)
	for i := range before {
		g.vars[i].moved = g.vars[i].moved || after[i]
	}
	g.emit("C => fmt.Println(\"C\")\n}")
	return func(m *machine) {
		var x enum
		if borrowed {
			x = m.env[e].(enum)
		} else {
			x = m.take(e).(enum)
		}
		switch x.tag {
		case 0:
			m.env[a] = x.vec
			abody(m)
			alast(m)
		case 1:
			m.env[b] = x.rec
			bbody(m)
			blast(m)
		default:
			m.println("C")
		}
	}
}
