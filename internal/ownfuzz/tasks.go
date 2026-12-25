package main

import "slices"

// Tasks, channels, shared and locked values and generators. Only the main task
// prints, so the output doesn't depend on the schedule.
func tasks() {
	// Tasks that borrow, joined by the end of the scope.
	nesting(func(g *G) action {
		a := g.pick(kVec, read)
		b := g.pick(kNest, read)
		if a == nil {
			return nil
		}
		// A task's borrow lasts to the end of its scope.
		return g.within("scope {", func() []action {
			done := freeze(a)
			defer done()
			t, u := g.name("t"), g.name("t")
			g.emit("%s := go sum(%s)", t, a.name)
			if b != nil {
				defer freeze(b)()
				g.emit("%s := go show%d(%s)", u, kNest, b.name)
			}
			body := g.block(g.count())
			g.emit("fmt.Println(\"%s\", %s.wait())", t, t)
			if b != nil {
				g.emit("fmt.Println(\"%s\", %s.wait())", u, u)
			}
			return []action{body, func(m *machine) {
				m.println(t, sum(vec(m, a)))
				if b != nil {
					m.println(u, show(m.env[b]))
				}
			}}
		})
	})
	// Tasks that change what they borrowed, each its own.
	nesting(func(g *G) action {
		a := g.pick(kVec, write)
		b := g.pick(kVec, write, a)
		if a == nil || b == nil {
			return nil
		}
		g.emit("scope {\ngo push_int(%s, 1)\ngo push_int(%s, 2)\n}", a.name, b.name)
		return func(m *machine) {
			m.env[a] = push(vec(m, a), 1)
			m.env[b] = push(vec(m, b), 2)
		}
	})
	// A task that takes a value and hands one back.
	flat(func(g *G) action {
		v := g.anyVar(move, func(v *Var) bool { return v.k != kFns })
		if v == nil {
			return nil
		}
		t, nm := g.name("t"), g.name("v")
		g.emit("%s := go through%d(%s)\n%s := %s.wait()", t, v.k, v.name, nm, t)
		v.moved = true
		w := g.declare(v.k, nm)
		return func(m *machine) { m.env[w] = m.take(v) }
	})
	// Values sent through a channel.
	flat(func(g *G) action {
		a := g.pick(kVec, move)
		b := g.pick(kVec, move, a)
		if a == nil || b == nil {
			return nil
		}
		ch, x := g.name("c"), g.name("x")
		g.emit("%s := make(chan []int, %d)\ngo send_all(%s.clone(), %s, %s)\nfor %s := range %s {\nfmt.Println(\"got\", show0(%s))\n}", ch, g.r.Intn(3), ch, a.name, b.name, x, ch, x)
		a.moved, b.moved = true, true
		return func(m *machine) {
			m.println("got", show(m.take(a)))
			m.println("got", show(m.take(b)))
		}
	})
	// A channel dropped with values still in it.
	flat(func(g *G) action {
		a := g.pick(kVec, move)
		n := g.pick(kNoisy, move)
		if a == nil {
			return nil
		}
		ch := g.name("c")
		g.emit("%s := make(chan []int, 2)\n%s <- %s", ch, ch, a.name)
		a.moved = true
		if n != nil {
			g.emit("%sn := make(chan Noisy, 2)\n%sn <- %s", ch, ch, n.name)
			n.moved = true
		}
		return func(m *machine) {
			m.take(a)
			if n != nil {
				m.take(n)
			}
		}
	})
	// A locked value changed by several tasks.
	flat(func(g *G) action {
		v := g.pick(kVec, move)
		if v == nil {
			return nil
		}
		mx, k := g.name("m"), 1+g.r.Intn(4)
		g.emit("%s := mutex(%s)\nscope {\nfor range %d {\ngo lock_push(%s)\n}\n}\n%s.with(func(x mut []int) {\nfmt.Println(\"locked\", show0(x))\n})", mx, v.name, k, mx, mx)
		v.moved = true
		return func(m *machine) {
			x := m.take(v).([]int)
			for range k {
				x = push(x, 1)
			}
			m.println("locked", show(x))
		}
	})
	// A shared value read by tasks that own a handle.
	flat(func(g *G) action {
		v := g.pick(kRec, move)
		if v == nil {
			return nil
		}
		s, t, u := g.name("s"), g.name("t"), g.name("t")
		g.emit("%s := shared(%s)\n%s := go read_shared(%s.clone())\n%s := go read_shared(%s)\nfmt.Println(\"shared\", %s.wait(), %s.wait())", s, v.name, t, s, u, s, t, u)
		v.moved = true
		return func(m *machine) {
			x := show(m.take(v))
			m.println("shared", x, x)
		}
	})
	// An owning closure run as a task.
	flat(func(g *G) action {
		v := g.pick(kNest, move)
		if v == nil {
			return nil
		}
		t := g.name("t")
		g.emit("%s := go run_int(own func() int {\nreturn show%d(%s)\n})\nfmt.Println(\"%s\", %s.wait())", t, kNest, v.name, t, t)
		v.moved = true
		return func(m *machine) { m.println(t, show(m.take(v))) }
	})
	// parallel over borrowed lists.
	flat(func(g *G) action {
		v := g.pick(kNest, read)
		if v == nil {
			return nil
		}
		nm := g.name("v")
		g.emit("%s := parallel(%s, func(x []int) int {\nreturn show0(x)\n})", nm, v.name)
		w := g.declare(kVec, nm)
		return func(m *machine) {
			out := []int{}
			for _, x := range m.env[v].([][]int) {
				out = append(out, show(x))
			}
			m.env[w] = out
		}
	})
	// A generator that owns a list, abandoned or run out.
	flat(func(g *G) action {
		v := g.pick(kNest, move)
		if v == nil {
			return nil
		}
		gn, x, stop := g.name("g"), g.name("x"), g.r.Intn(4)
		g.emit("%s := gen_nest(%s)\n{\nn := 0\nfor %s := range %s {\nfmt.Println(\"yield\", show0(%s))\nn++\nif n > %d {\nbreak\n}\n}\n}", gn, v.name, x, gn, x, stop)
		v.moved = true
		return func(m *machine) {
			for i, y := range slices.Clone(m.take(v).([][]int)) {
				m.println("yield", show(y))
				if i+1 > stop {
					break
				}
			}
		}
	})
	// A generator handed to another task.
	flat(func(g *G) action {
		v := g.pick(kNest, move)
		if v == nil {
			return nil
		}
		gn, t := g.name("g"), g.name("t")
		g.emit("%s := gen_nest(%s)\n%s := go drain(%s)\nfmt.Println(\"%s\", %s.wait())", gn, v.name, t, gn, t, t)
		v.moved = true
		return func(m *machine) {
			n := 0
			for _, y := range m.take(v).([][]int) {
				n = n*7 + show(y)
			}
			m.println(t, n)
		}
	})
	// One closure called by several tasks at once: borrowing or owning, it
	// only reads.
	nesting(func(g *G) action {
		a := g.anyVar(read, func(v *Var) bool { return v.k != kNoisy && v.k != kBag })
		if a == nil {
			return nil
		}
		// A list of funcs may hold borrows, so an own func can't take it.
		own := a.k != kFns && a.allows(move, g.loopBase) && g.pct(50)
		return g.within("if always() {", func() []action {
			f := g.name("f")
			if own {
				g.emit("%s := own func() int {\nreturn show%d(%s)\n}", f, a.k, a.name)
				a.moved = true
			} else {
				g.emit("%s := func() int {\nreturn show%d(%s)\n}", f, a.k, a.name)
				defer freeze(a)()
			}
			t, u := g.name("t"), g.name("t")
			g.emit("scope {\n%s := go apply(%s)\n%s := go apply(%s)\nfmt.Println(\"%s\", %s.wait(), %s.wait(), %s())\n}", t, f, u, f, f, t, u, f)
			// The model looks before the value is taken.
			return []action{func(m *machine) {
				x := show(m.env[a])
				m.println(f, x, x, x)
				if own {
					m.take(a)
				}
			}}
		})
	})
}
