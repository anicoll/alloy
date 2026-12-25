package main

import (
	"fmt"
	"strings"
)

// Boxes and own closures that may or may not leave the function, for
// opt/frame.go: moved between locals, on some paths only, one per round of a
// loop, handed to calls, kept, or left behind by break and continue.

const boxPrelude = `
func bump_box(p mut int) { p += 3 }

func keep_box(xs mut []*int, p own *int) { xs.append(p) }

func eat_box(p own *int) int { return *p }

func pass_box(p own *int) *int { return p }

func twice(f func() int) int { return f() * 3 + f() }

func run_later(f own func() int, n int) int {
	if n > 0 {
		return run_later(f, n - 1)
	}
	return twice(f)
}

func hold_fn(f own func() int) func() int { return f }
`

func boxes() {
	// Any value in a box, looked at, moved about and taken out or dropped.
	flat(func(g *G) action {
		v := g.anyVar(move, nil)
		if v == nil {
			return nil
		}
		b := g.name("b")
		g.emit("%s := box(%s)", b, v.name)
		v.moved = true
		look := func(b string) { g.emit("fmt.Println(\"box\", show%d(*%s))", v.k, b) }
		look(b)
		prints := 1
		switch g.r.Intn(5) {
		case 0: // another local
			c := g.name("b")
			g.emit("%s := %s", c, b)
			look(c)
			b, prints = c, 2
		case 1: // on one path, and dropped there
			c, stay := g.name("b"), g.pct(50)
			g.emit("if len(\"%s\") > 0 {\n%s := %s", map[bool]string{true: "", false: "x"}[stay], c, b)
			look(c)
			if stay {
				g.emit("} else {")
				look(b)
			}
			g.emit("}")
			return func(m *machine) {
				x := m.take(v)
				m.println("box", show(x))
				m.println("box", show(x))
			}
		case 2: // to a task by borrow
			t := g.name("t")
			g.emit("scope {\n%s := go show%d(*%s)\nfmt.Println(\"box\", %s.wait())\n}", t, v.k, b, t)
			prints = 2
		case 3: // into a list
			c := g.name("l")
			g.emit("%s := []*%s{}\n%s.append(%s)\nfmt.Println(\"box\", show%d(*%s[0]))", c, typeName[v.k], c, b, v.k, c)
			return func(m *machine) {
				x := m.take(v)
				m.println("box", show(x))
				m.println("box", show(x))
			}
		}
		var out *Var
		if g.pct(50) {
			w := g.name("v")
			g.emit("%s := move(*%s)", w, b)
			out = g.declare(v.k, w)
		}
		return func(m *machine) {
			x := m.take(v)
			for range prints {
				m.println("box", show(x))
			}
			if out != nil {
				m.env[out] = x
			}
		}
	})

	// One box per round; prev and cur may be two of one place.
	flat(func(g *G) action {
		n, k := 1+g.r.Intn(6), g.r.Intn(6)
		i, s, b, p, l := g.name("i"), g.name("s"), g.name("b"), g.name("p"), g.name("l")
		var steps []func(cur *int, i int, st *state) int // 1: continue, 2: break
		var body strings.Builder
		uses := g.r.Intn(4)
		for range uses {
			switch at := g.r.Intn(n + 1); g.r.Intn(4) {
			case 0:
				fmt.Fprintf(&body, "bump_box(*%s)\n", b)
				steps = append(steps, func(c *int, _ int, _ *state) int { *c += 3; return 0 })
			case 1:
				fmt.Fprintf(&body, "if %s == %d {\ncontinue\n}\n", i, at)
				steps = append(steps, func(_ *int, i int, _ *state) int { return map[bool]int{true: 1}[i == at] })
			case 2:
				fmt.Fprintf(&body, "if %s == %d {\nbreak\n}\n", i, at)
				steps = append(steps, func(_ *int, i int, _ *state) int { return map[bool]int{true: 2}[i == at] })
			case 3:
				fmt.Fprintf(&body, "%s = %s * 3 + *%s + *%s\n", s, s, b, p)
				steps = append(steps, func(c *int, _ int, st *state) int { st.s = st.s*3 + *c + st.prev; return 0 })
			}
		}
		end := g.r.Intn(6)
		body.WriteString([]string{
			fmt.Sprintf("%s += *%s\n", s, b),
			fmt.Sprintf("%s = %s\n", p, b),
			fmt.Sprintf("%s += eat_box(%s)\n", s, b),
			fmt.Sprintf("keep_box(%s, %s)\n", l, b),
			fmt.Sprintf("%s = box(*%s + *%s)\n", p, p, b),
			fmt.Sprintf("swap(%s, %s)\n%s += *%s\n", p, b, s, b),
		}[end])
		g.emit("%s := 0\n%s := box(%d)\n%s := []*int{}\nfor %s := 0; %s < %d; %s++ {\n%s := box(%s + %d)\n%s%s += *%s\n}",
			s, p, k, l, i, i, n, i, b, i, k, body.String(), s, p)
		g.emit("for _, x := range %s {\n%s += *x\n}\nfmt.Println(\"boxes\", %s, *%s)", l, s, s, p)
		return func(m *machine) {
			st := state{prev: k}
			var kept []int
		loop:
			for i := range n {
				cur := i + k
				for _, f := range steps {
					switch f(&cur, i, &st) {
					case 1:
						continue loop
					case 2:
						break loop
					}
				}
				switch end {
				case 1:
					st.prev = cur
				case 0, 2:
					st.s += cur
				case 3:
					kept = append(kept, cur)
				case 4:
					st.prev += cur
				case 5:
					st.prev, cur = cur, st.prev
					st.s += cur
				}
				st.s += st.prev
			}
			for _, x := range kept {
				st.s += x
			}
			m.println("boxes", st.s, st.prev)
		}
	})

	// An own closure with a value of its own, used here or handed on.
	flat(func(g *G) action {
		v := g.anyVar(move, nil)
		if v == nil {
			return nil
		}
		f, w := g.name("f"), g.name("f")
		k := g.r.Intn(9)
		g.emit("%s := own func() int { return show%d(%s) + %d }", f, v.k, v.name, k)
		v.moved = true
		times := 1
		switch g.r.Intn(6) {
		case 0:
			g.emit("fmt.Println(\"fn\", %s())", f)
		case 1:
			g.emit("fmt.Println(\"fn\", twice(%s))", f)
			times = 4
		case 2:
			g.emit("fmt.Println(\"fn\", run_later(%s, %d))", f, g.r.Intn(3))
			times = 4
		case 3:
			g.emit("%s := hold_fn(%s)\nfmt.Println(\"fn\", %s())", w, f, w)
		case 4:
			g.emit("%s := %s\nfmt.Println(\"fn\", run_int(%s))", w, f, w)
		case 5:
			t := g.name("t")
			g.emit("scope {\n%s := go twice(%s)\nfmt.Println(\"fn\", %s.wait())\n}", t, f, t)
			times = 4
		}
		return func(m *machine) { m.println("fn", (show(m.take(v))+k)*times) }
	})
}

type state struct{ s, prev int }

func init() { boxes() }
