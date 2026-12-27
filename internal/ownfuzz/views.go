package main

import (
	"fmt"
	"slices"
)

// Structs and enums that borrow: a reader that cuts parts off a list, keeps
// some, and has a list of its own that parts can borrow from too.

const viewPrelude = `
type Part struct {
	of &[]int
	n  int
}

type Look enum {
	One(Part)
	Own([]int)
	Non
}

type Reader struct {
	src  &[]int
	at   int
	buf  []int
	got  []Part
	last Look
}

func reader(xs []int) Reader { return Reader{src: xs, buf: []int{7}, last: Look.Non} }

// next borrows the list, not the reader.
func (r mut Reader) next(n int) Part {
	a := r.at
	r.at = min(a + n, len(r.src))
	return Part{of: r.src[a:r.at], n: n}
}

func (r mut Reader) later(n int, k int) Part {
	if k == 0 {
		return r.next(n)
	}
	r.at = min(r.at + 1, len(r.src))
	return r.later(n, k - 1)
}

func (r mut Reader) keep(p Part) { r.got.append(p) }

func (r mut Reader) turn(xs []int) {
	r.src = xs
	r.at = 0
}

// mine borrows the reader itself.
func (r mut Reader) mine(n int) Part {
	r.buf.append(n)
	return Part{of: r.buf, n: n}
}

func (r Reader) first(d Part) Part {
	if len(r.got) > 0 {
		return r.got[0]
	}
	return d
}

func longer(a Part, b Part) Part {
	if len(a.of) > len(b.of) {
		return a
	}
	return b
}

func show_part(p Part) int { return show0(p.of) * 10 + p.n }

func show_look(k Look) int {
	return match k {
		One(p) => show_part(p)
		Own(v) => show0(v) + 1
		Non => 0
	}
}

func show_reader(r Reader) int {
	t := show0(r.src) + r.at + show0(r.buf) + show_look(r.last)
	for _, p := range r.got {
		t = t * 7 + show_part(p)
	}
	return t
}

func gather(ps mut []Part, r mut Reader, n int) {
	for r.at < len(r.src) {
		ps.append(r.next(n))
	}
}
`

type part struct {
	of []int
	n  int
}

func (p part) show() int { return show(p.of)*10 + p.n }

type reader struct {
	src  []int
	at   int
	own  []int
	got  []part
	last int
}

func (r *reader) next(n int) part {
	a := r.at
	r.at = min(a+n, len(r.src))
	return part{r.src[a:r.at], n}
}

func (r *reader) show() int {
	t := show(r.src) + r.at + show(r.own) + r.last
	for _, p := range r.got {
		t = t*7 + p.show()
	}
	return t
}

func views() {
	nesting(func(g *G) action {
		xs, ys := g.pick(kVec, read), g.pick(kVec, read)
		if xs == nil {
			return nil
		}
		return g.region(func() []action {
			defer freeze(xs, ys)()
			r := g.name("e")
			g.emit("%s := reader(%s)", r, xs.name)
			var st *reader
			var names []string // of the parts that borrow a list, not the reader
			parts := map[string]*part{}
			list := []action{func(m *machine) {
				st = &reader{src: vec(m, xs), own: []int{7}}
			}}
			do := func(f func(m *machine)) { list = append(list, f) }
			some := func() string { return names[g.r.Intn(len(names))] }
			add := func(code string, f func() part) {
				nm := g.name("p")
				g.emit("%s := %s", nm, code)
				g.emit("_ = %s.n", nm)
				names = append(names, nm)
				p := &part{}
				parts[nm] = p
				do(func(*machine) { *p = f() })
			}
			n0 := g.r.Intn(4)
			add(fmt.Sprintf("%s.next(%d)", r, n0), func() part { return st.next(n0) })
			for range 2 + g.r.Intn(6) {
				n, k := g.r.Intn(4), g.r.Intn(3)
				a, b := some(), some()
				p, q := parts[a], parts[b]
				switch g.r.Intn(14) {
				case 0, 1:
					add(fmt.Sprintf("%s.next(%d)", r, n), func() part { return st.next(n) })
				case 2:
					add(fmt.Sprintf("%s.later(%d, %d)", r, n, k), func() part {
						st.at = min(st.at+k, len(st.src))
						return st.next(n)
					})
				case 3:
					add(fmt.Sprintf("longer(%s, %s)", a, b), func() part {
						if len(p.of) > len(q.of) {
							return *p
						}
						return *q
					})
				case 4:
					g.emit("%s.keep(%s)", r, a)
					do(func(*machine) { st.got = append(st.got, *p) })
				case 5:
					g.emit("%s.turn(%s)", r, ys.name)
					do(func(m *machine) { st.src, st.at = vec(m, ys), 0 })
				case 6:
					g.emit("fmt.Println(\"mine\", show_part(%s.mine(%d)))", r, n)
					do(func(m *machine) {
						st.own = append(st.own, n)
						m.println("mine", part{st.own, n}.show())
					})
				case 7:
					add(fmt.Sprintf("%s.first(%s)", r, a), func() part {
						if len(st.got) > 0 {
							return st.got[0]
						}
						return *p
					})
				case 8:
					code := []string{"Look.One(" + a + ")", "Look.Own(" + a + ".of.clone())", "Look.Non"}[k]
					g.emit("%s.last = %s", r, code)
					do(func(*machine) { st.last = []int{p.show(), show(p.of) + 1, 0}[k] })
				case 9:
					g.emit("scope {\ngo %s.keep(%s)\n}", r, a)
					do(func(*machine) { st.got = append(st.got, *p) })
				case 10:
					l := g.name("x")
					g.emit("%s := []Part{%s}\ngather(%s, %s, %d)\nfor _, q := range %s {\nfmt.Println(\"part\", show_part(q))\n}", l, a, l, r, n+1, l)
					do(func(m *machine) {
						m.println("part", p.show())
						for st.at < len(st.src) {
							m.println("part", st.next(n+1).show())
						}
					})
				case 11:
					f := g.name("f")
					g.emit("%s := func(n int) Part { return longer(%s.next(n), %s) }", f, r, a)
					// Nothing is known of a func value: the result borrows r.
					g.emit("fmt.Println(\"closure\", show_part(%s(%d)))", f, n)
					do(func(m *machine) {
						x := st.next(n)
						if len(x.of) <= len(p.of) {
							x = *p
						}
						m.println("closure", x.show())
					})
				case 12:
					w := g.name("e")
					g.emit("%s := %s", w, r) // moved
					r = w
				case 13:
					g.emit("%s.buf = []int{%d}", r, n)
					do(func(*machine) { st.own = []int{n} })
				}
				if g.pct(30) {
					list = append(list, g.block(1))
				}
			}
			g.emit("fmt.Println(\"reader\", show_reader(%s))", r)
			do(func(m *machine) { m.println("reader", st.show()) })
			for _, nm := range slices.Clone(names) {
				p := parts[nm]
				if g.pct(60) {
					g.emit("fmt.Println(\"part\", show_part(%s))", nm)
					do(func(m *machine) { m.println("part", p.show()) })
				}
			}
			return list
		})
	})
}

func init() { views() }
