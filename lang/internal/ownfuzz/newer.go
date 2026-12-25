package main

// Struct patterns, range move, interface values with type switches and
// conversions, embedding and local types.

const newerPrelude = `
type Item interface {
	Show() int
	mut Add(n int)
}

type Shower interface {
	Show() int
}

type Box struct {
	v []int
}

func (b Box) Show() int { return show0(b.v) }
func (b mut Box) Add(n int) { push_int(b.v, n) }

// Emb has the fields of a Rec and a value with a drop method.
type Emb struct {
	Rec
	Noisy
	more []int
}

func (e Emb) Show() int { return show2(e.Rec) + show0(e.more) }
func (e mut Emb) Add(n int) { push_int(e.vals, n) }

func mk_item(a own []int, n own Noisy, box bool) Item {
	if box {
		return Box{a}
	}
	id := n.id
	return Emb{Rec: Rec{name: "nn".clone(), vals: a}, Noisy: n, more: []int{id}}
}

func look(s Shower) int {
	return s.Show()
}
`

func newer() {
	// A record taken apart: its parts moved to variables.
	flat(func(g *G) action {
		r := g.pick(kRec, move)
		if r == nil {
			return nil
		}
		s, v := g.name("v"), g.name("v")
		g.emit("Rec { name: %s, vals: %s } := move(%s)", s, v, r.name)
		r.moved = true
		a, b := g.declare(kStr, s), g.declare(kVec, v)
		return func(m *machine) {
			x := m.take(r).(rec)
			m.env[a], m.env[b] = x.name, x.vals
		}
	})
	// Only one part wanted; the other is dropped.
	flat(func(g *G) action {
		r := g.pick(kRec, move)
		if r == nil {
			return nil
		}
		v := g.name("v")
		g.emit("Rec { vals: %s, .. } := move(%s)", v, r.name)
		r.moved = true
		b := g.declare(kVec, v)
		return func(m *machine) { m.env[b] = m.take(r).(rec).vals }
	})
	// The parts borrowed.
	nesting(func(g *G) action {
		r := g.pick(kRec, read)
		if r == nil {
			return nil
		}
		return g.region(func() []action {
			defer freeze(r)()
			s, v := g.name("p"), g.name("p")
			g.emit("Rec { name: %s, vals: %s } := %s", s, v, r.name)
			a, b := g.declare(kStr, s), g.declare(kVec, v)
			a.ro, b.ro = true, true
			body := g.block(g.count())
			x, y := g.printVar(a), g.printVar(b)
			return []action{func(m *machine) {
				z := m.env[r].(rec)
				m.env[a], m.env[b] = z.name, z.vals
			}, body, x, y}
		})
	})

	// The elements moved out of a list; those not reached are dropped.
	nesting(func(g *G) action {
		k := []kind{kNest, kRecs, kBag}[g.r.Intn(3)]
		l := g.pick(k, move)
		if l == nil {
			return nil
		}
		l.moved = true
		i, nm := g.name("i"), g.name("e")
		g.emit("for %s, %s := range move(%s) {", i, nm, l.name)
		base := g.loopBase
		g.depth++
		g.loopBase = g.depth
		n := len(g.vars)
		e := g.declare(map[kind]kind{kNest: kVec, kRecs: kRec, kBag: kNoisy}[k], nm)
		body := g.block(g.count())
		last := func(*machine) {}
		if e.allows(read, 0) {
			last = g.printVar(e)
		}
		g.vars = g.vars[:n]
		g.depth--
		g.loopBase = base
		stop := g.r.Intn(6)
		g.emit("if %s == %d {\nbreak\n}\n}", i, stop)
		return func(m *machine) {
			var xs []any
			switch l := m.take(l).(type) {
			case [][]int:
				for _, x := range l {
					xs = append(xs, x)
				}
			case []rec:
				for _, x := range l {
					xs = append(xs, x)
				}
			case []*noisy:
				for _, x := range l {
					xs = append(xs, x)
				}
			}
			for i, x := range xs {
				m.env[e] = x
				body(m)
				last(m)
				if i == stop {
					break
				}
			}
		}
	})

	// An interface value: changed, lent as another interface, looked into and
	// taken apart by type.
	nesting(func(g *G) action {
		v, n := g.pick(kVec, move), g.pick(kNoisy, move)
		if v == nil || n == nil {
			return nil
		}
		it, box, more := g.name("x"), g.pct(50), g.r.Intn(9)
		g.emit("%s := mk_item(%s, %s, len(\"%s\") > 0)", it, v.name, n.name, map[bool]string{true: "b"}[box])
		v.moved, n.moved = true, true
		return g.region(func() []action {
			g.emit("%s.Add(%d)", it, more)
			g.emit("fmt.Println(\"item\", %s.Show(), look(%s))", it, it)
			g.emit("match %s {\nb Box => b.v.append(1)\ne Emb => e.more.append(2)\n_ => {}\n}", it)
			g.emit("fmt.Println(\"item\", %s.Show())", it)
			var x []int
			var y *noisy
			start := func(m *machine) {
				x, y = push(m.take(v).([]int), more), m.take(n).(*noisy)
				first := func(rest []int) int {
					if box {
						return show(x)
					}
					return 2000 + show(x) + show(rest)
				}
				t := first([]int{y.id})
				m.println("item", t, t)
				if box {
					x = append(x, 1)
				}
				m.println("item", first([]int{y.id, 2}))
			}
			// Both arms may move; each starts from the same state.
			arm := func(open, get string) (*Var, action, action) {
				g.emit("%s", open)
				g.depth++
				at := len(g.vars)
				nm := g.name("v")
				g.emit(get, nm)
				w := g.declare(kVec, nm)
				body := g.block(g.count())
				last := action(func(*machine) {})
				if w.allows(read, 0) {
					last = g.printVar(w)
				}
				g.vars = g.vars[:at]
				g.depth--
				g.emit("}")
				return w, body, last
			}
			before := make([]bool, len(g.vars))
			for i, x := range g.vars {
				before[i] = x.moved
			}
			g.emit("match move(%s) {", it)
			a, abody, alast := arm("b Box => {", "%s := move(b.v)")
			after := make([]bool, len(before))
			for i := range before {
				after[i], g.vars[i].moved = g.vars[i].moved, before[i]
			}
			b, bbody, blast := arm("e Emb => {", "Rec { vals: %s, .. } := move(e.Rec)")
			for i := range before {
				g.vars[i].moved = g.vars[i].moved || after[i]
			}
			g.emit("_ => {}\n}")
			return []action{start, func(m *machine) {
				if box {
					m.env[a] = x
					abody(m)
					alast(m)
				} else {
					m.env[b] = x
					bbody(m)
					blast(m)
				}
			}}
		})
	})

	// A type of the function's own that holds two values, taken apart again.
	flat(func(g *G) action {
		v := g.anyVar(move, nil)
		if v == nil {
			return nil
		}
		w := g.anyVar(move, func(w *Var) bool { return w != v })
		if w == nil {
			return nil
		}
		t, x, a, b := g.name("Loc"), g.name("x"), g.name("v"), g.name("v")
		g.emit("type %s struct {\na %s\nb %s\n}", t, typeName[v.k], typeName[w.k])
		g.emit("%s := %s{a: %s, b: %s}", x, t, v.name, w.name)
		g.emit("fmt.Println(\"loc\", show%d(%s.a), show%d(%s.b))", v.k, x, w.k, x)
		g.emit("%s { a: %s, b: %s } := move(%s)", t, a, b, x)
		v.moved, w.moved = true, true
		c, d := g.declare(v.k, a), g.declare(w.k, b)
		return func(m *machine) {
			p, q := m.take(v), m.take(w)
			m.println("loc", show(p), show(q))
			m.env[c], m.env[d] = p, q
		}
	})
	// The same in one box on the heap, with a promoted field changed.
	flat(func(g *G) action {
		r, n := g.pick(kRec, move), g.pick(kNoisy, move)
		if r == nil || n == nil {
			return nil
		}
		x, v, k := g.name("x"), g.name("v"), g.r.Intn(9)
		g.emit("%s := box(Emb{Rec: %s, Noisy: %s, more: []int{}})", x, r.name, n.name)
		g.emit("push_int(%s.vals, %d)\nfmt.Println(\"emb\", %s.Show(), %s.id)", x, k, x, x)
		g.emit("%s := replace(%s.Rec, Rec{name: \"\".clone(), vals: []int{}})", v, x)
		r.moved, n.moved = true, true
		w := g.declare(kRec, v)
		return func(m *machine) {
			y, z := m.take(r).(rec), m.take(n).(*noisy)
			y.vals = push(y.vals, k)
			m.println("emb", show(y), z.id)
			m.env[w] = y
		}
	})
}

func init() { newer() }
