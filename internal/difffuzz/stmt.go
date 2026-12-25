package main

import (
	"fmt"
	"strings"
)

// decl declares a new variable of type t holding value.
func (g *Gen) decl(t *Type, value *Node) (*Var, *Node) {
	v := g.declare(t)
	if g.pct(25) || value.lit && t.K == Option {
		return v, n(fmt.Sprintf("var %s %s = $0\n_ = %s", v.A, t.a(), v.A), fmt.Sprintf("var %s %s = $0\n_ = %s", v.G, t.g(), v.G), value)
	}
	return v, n(v.A+" := $0\n_ = "+v.A, v.G+" := $0\n_ = "+v.G, typed(value, t))
}

// show prints a value.
func (g *Gen) show(x *Node, t *Type) *Node {
	if hasMap(t) {
		g.dumps[t.id()] = t
		return s("dump_"+t.id()+"($0)\nfmt.Println()", x)
	}
	if (t.K == Int || t.K == Float || t.K == String || t.K == Bool) && g.pct(40) {
		f, _ := g.verb(&Type{K: t.K, Name: t.Name, Bits: t.Bits, Signed: t.Signed})
		if !strings.ContainsAny(f[len(f)-1:], "cqU") || t.K == String {
			return s(fmt.Sprintf("fmt.Printf(%q, $0, $0)", "["+f+"] %v\n"), x)
		}
	}
	return s("fmt.Println($0)", x)
}

func hasMap(t *Type) bool {
	switch t.K {
	case Map:
		return true
	case List, Array, Option:
		return hasMap(t.Elem)
	case Struct:
		for _, f := range t.Fields {
			if hasMap(f) {
				return true
			}
		}
	case Enum:
		for _, v := range t.Variants {
			for _, f := range v {
				if hasMap(f) {
					return true
				}
			}
		}
	}
	return false
}

// block generates count statements in a new scope.
func (g *Gen) block(count int) *Node {
	end := g.scope()
	defer end()
	b := block()
	for i := 0; i < count; i++ {
		g.stmt(b)
	}
	return b
}

func (g *Gen) small() int { return 1 + g.r.Intn(3) }

// mutPlace picks a writable place among the variables of a kind.
func (g *Gen) mutPlace(ok func(*Type) bool) (place, bool) {
	var types []*Type
	seen := map[string]bool{}
	var walk func(t *Type, d int)
	walk = func(t *Type, d int) {
		if ok(t) && !seen[t.Name] {
			seen[t.Name] = true
			types = append(types, t)
		}
		if d > 2 {
			return
		}
		switch t.K {
		case Struct:
			for _, f := range t.Fields {
				walk(f, d+1)
			}
		case Array:
			walk(t.Elem, d+1)
		}
	}
	for _, v := range g.visible(func(v *Var) bool { return !v.Ro && v.frozen == 0 }) {
		walk(v.T, 0)
	}
	if len(types) == 0 {
		return place{}, false
	}
	ps := g.places(pick(g, types), true)
	if len(ps) == 0 {
		return place{}, false
	}
	return pick(g, ps), true
}

func isScalar(t *Type) bool { return t.K == Int || t.K == Float || t.K == Bool || t.K == String }

func (g *Gen) stmt(b *Node) {
	g.budget = 0
	nest := g.depthOfBlocks()
	switch g.r.Intn(34) {
	case 0, 1, 2:
		t := g.anyType()
		_, d := g.decl(t, g.expr(t))
		b.add(d)
	case 3, 4:
		if p, ok := g.mutPlace(func(*Type) bool { return true }); ok {
			// The value is made first: it may read the destination.
			b.add(s("$0 = $1", p.n, g.expr(p.t)))
		}
	case 5:
		p, ok := g.mutPlace(func(t *Type) bool { return t.K == Int || t.K == Float || t.K == String })
		if !ok {
			return
		}
		t := p.t
		var op string
		var y *Node
		switch t.K {
		case String:
			op, y = "+=", g.expr(tString)
			// Keep strings short inside loops.
			if nest > 0 {
				y = lit(`"z"`, `"z"`)
			}
		case Float:
			op, y = pick(g, []string{"+=", "-=", "*=", "/="}), typed(g.expr(t), t)
		default:
			op = pick(g, []string{"+=", "-=", "*=", "&=", "|=", "^=", "<<=", ">>=", "/=", "%=", "++", "--"})
			switch op {
			case "++", "--":
				b.add(s("$0"+op, p.n))
				return
			case "<<=", ">>=":
				ct := pick(g, intTypes[5:])
				y = g.expr(ct)
			case "/=", "%=":
				y = n("nz["+t.a()+"]($0)", "nz["+t.g()+"]($0)", g.expr(t))
			default:
				y = g.expr(t)
			}
		}
		b.add(s("$0 "+op+" $1", p.n, y))
	case 6, 7:
		if ps := g.visible(func(v *Var) bool { return true }); len(ps) > 0 {
			v := pick(g, ps)
			p := pick(g, g.places(v.T, false))
			b.add(g.show(p.n, p.t))
		}
	case 8:
		var args []*Node
		var f []string
		for i := g.r.Intn(3); i >= 0; i-- {
			t := g.scalar()
			verb, a := g.verb(t)
			f = append(f, verb)
			args = append(args, a)
		}
		b.add(s(fmt.Sprintf("fmt.Printf(%q, $0)", "<"+strings.Join(f, "|")+">\n"), join(", ", args)))
	case 9:
		if nest < 3 {
			c := g.expr(tBool)
			if c.lit {
				c = typed(c, tBool)
			}
			then := g.block(g.small())
			if g.pct(50) {
				b.add(s("if $0 {\n$1}", s("($0)", c), then))
			} else {
				b.add(s("if $0 {\n$1} else {\n$2}", s("($0)", c), then, g.block(g.small())))
			}
		}
	case 10, 11:
		if nest < 2 {
			g.loop(b)
		}
	case 12:
		if len(g.loops) > 0 {
			l := pick(g, g.loops)
			tok := pick(g, []string{"break", "continue"})
			b.add(s("if ($0) {\n"+tok+" "+l+"\n}", typed(g.expr(tBool), tBool)))
		}
	case 13:
		if nest < 3 {
			g.switchStmt(b)
		}
	case 14:
		if nest < 3 {
			g.matchStmt(b)
		}
	case 15, 16, 17:
		g.listStmt(b)
	case 18:
		g.mapStmt(b)
	case 19:
		if !g.inDefer {
			// Strings are left out: Alloy may still borrow them after the call.
			t := g.scalar()
			for t.K == String {
				t = g.scalar()
			}
			g.n++
			b.add(s(fmt.Sprintf("defer fmt.Println(\"defer%d\", $0)", g.n), typed(g.expr(t), t)))
		}
	case 20:
		if nest < 2 {
			g.closureBlock(b)
		}
	case 21, 22, 23:
		g.callStmt(b)
	case 24:
		g.tryStmt(b)
	case 25:
		if g.ret != nil {
			b.add(s("if ($0) {\nreturn $1\n}", typed(g.expr(tBool), tBool), g.retValue()))
		}
	case 26:
		t := g.scalar()
		ps := g.places(t, true)
		if len(ps) >= 2 {
			x, y := pick(g, ps), pick(g, ps)
			if x.root != y.root {
				b.add(s("$0, $1 = $1, $0", x.n, y.n))
			}
		}
	case 27:
		g.windowStmt(b)
	case 28:
		if nest < 3 {
			g.ifSome(b)
		}
	case 29:
		s0 := g.expr(tString)
		if nest < 2 {
			i, r := g.name("i"), g.name("r")
			end := g.scope()
			iv := &Var{A: i, G: i, T: tInt, Ro: true}
			rv := &Var{A: r, G: r, T: intTypes[3], Ro: true}
			g.vars = append(g.vars, iv, rv)
			body := g.block(g.small())
			end()
			b.add(s("for "+i+", "+r+" := range $0 {\nfmt.Println("+i+", "+r+", string("+r+"))\n$1}", s("($0)", typed(s0, tString)), body))
		}
	case 30:
		// Move a variable and give it a new value.
		if ps := g.visible(func(v *Var) bool { return !v.Ro && !v.Borrow && v.frozen == 0 && !v.T.copyType() }); len(ps) > 0 {
			v := pick(g, ps)
			v.hidden++
			val := g.expr(v.T)
			v.hidden--
			w := g.declare(v.T)
			b.add(n(w.A+" := move("+v.A+")\n_ = "+w.A+"\n"+v.A+" = $0", w.G+" := "+v.G+"\n_ = "+w.G+"\n"+v.G+" = $0", val))
		}
	default:
		t := g.anyType()
		_, d := g.decl(t, g.expr(t))
		b.add(d)
	}
}

func (g *Gen) depthOfBlocks() int { return len(g.loops) + g.depthBlocks }

func (g *Gen) loop(b *Node) {
	label := g.name("L")
	i := g.name("i")
	count := 1 + g.r.Intn(5)
	end := g.scope()
	defer end()
	g.loops = append(g.loops, label)
	defer func() { g.loops = g.loops[:len(g.loops)-1] }()
	// The label is always used, as Go insists.
	use := "if never() {\ncontinue " + label + "\n}\n"
	switch g.r.Intn(4) {
	case 0:
		g.vars = append(g.vars, &Var{A: i, G: i, T: tInt, Ro: true})
		b.add(s(fmt.Sprintf("%s:\nfor %s := 0; %s < %d; %s++ {\n%s$0}", label, i, i, count, i, use), g.block(g.small()+1)))
	case 1:
		g.vars = append(g.vars, &Var{A: i, G: i, T: tInt, Ro: true})
		b.add(n(fmt.Sprintf("%s:\nfor %s := range %d {\n_ = %s\n%s$0}", label, i, count, i, use),
			fmt.Sprintf("%s:\nfor %s := range %d {\n_ = %s\n%s$0}", label, i, count, i, use), g.block(g.small()+1)))
	default:
		var ls []*Type
		for _, v := range g.visible(func(v *Var) bool { return v.T.K == List || v.T.K == Array }) {
			ls = append(ls, v.T)
		}
		if len(ls) == 0 {
			g.vars = append(g.vars, &Var{A: i, G: i, T: tInt, Ro: true})
			b.add(s(fmt.Sprintf("%s:\nfor %s := %d; %s > 0; %s-- {\n%s$0}", label, i, count, i, i, use), g.block(g.small()+1)))
			return
		}
		p := pick(g, g.places(pick(g, ls), false))
		x := g.name("x")
		p.root.frozen++
		defer func() { p.root.frozen-- }()
		g.vars = append(g.vars, &Var{A: i, G: i, T: tInt, Ro: true}, &Var{A: x, G: x, T: p.t.Elem, Ro: true, Borrow: true})
		b.add(n(fmt.Sprintf("%s:\nfor %s, %s := range $0 {\n_, _ = %s, %s\n%s$1}", label, i, x, i, x, use),
			fmt.Sprintf("%s:\nfor %s, %s := range $0 {\n_, _ = %s, %s\n%s$1}", label, i, x, i, x, use), p.n, g.block(g.small()+1)))
	}
}

func (g *Gen) nested(count int) *Node {
	g.depthBlocks++
	defer func() { g.depthBlocks-- }()
	return g.block(count)
}

func (g *Gen) switchStmt(b *Node) {
	var cases []*Node
	if g.pct(60) {
		t := pick(g, []*Type{tInt, intTypes[6], tString, intTypes[1]})
		var tag *Node
		if t.K == Int {
			tag = s("($0 & 7)", typed(g.expr(t), t))
		} else {
			tag = typed(g.expr(t), t)
		}
		used := map[int]bool{}
		for i := g.r.Intn(3) + 1; i > 0; i-- {
			var vals []string
			for j := g.r.Intn(3); j >= 0; j-- {
				k := g.r.Intn(8)
				if used[k] {
					continue
				}
				used[k] = true
				if t.K == String {
					vals = append(vals, keyName(k))
				} else {
					vals = append(vals, fmt.Sprint(k))
				}
			}
			if len(vals) > 0 {
				cases = append(cases, s("case "+strings.Join(vals, ", ")+":\n$0", g.nested(g.small())))
			}
		}
		if g.pct(60) {
			cases = append(cases, s("default:\n$0", g.nested(g.small())))
		}
		b.add(s("switch $0 {\n$1}", tag, join("\n", cases)))
		return
	}
	for i := g.r.Intn(3) + 1; i > 0; i-- {
		c := typed(g.expr(tBool), tBool)
		cases = append(cases, s("case $0:\n$1", c, g.nested(g.small())))
	}
	if g.pct(60) {
		cases = append(cases, s("default:\n$0", g.nested(g.small())))
	}
	b.add(s("switch {\n$0}", join("\n", cases)))
}

// enumPlace picks a visible place of an enum type, or declares one.
func (g *Gen) enumPlace(b *Node) (place, bool) {
	t := pick(g, g.enums)
	ps := g.places(t, false)
	if len(ps) == 0 {
		v, d := g.decl(t, g.expr(t))
		b.add(d)
		return place{n(v.A, v.G), t, v}, true
	}
	return pick(g, ps), true
}

// arms makes one arm per variant, or some and a wildcard. body gets the
// variables the arm binds in scope.
func (g *Gen) arms(t *Type, body func() *Node) (a, gs []*Node) {
	rest := len(t.Variants)
	if g.pct(30) {
		rest = g.r.Intn(len(t.Variants))
	}
	for i := 0; i < rest; i++ {
		end := g.scope()
		var an, gn []string
		binds, uses := "", ""
		for j, ft := range t.Variants[i] {
			if g.pct(20) {
				an = append(an, "_")
				continue
			}
			x := g.name("b")
			an = append(an, x)
			gn = append(gn, x)
			binds += fmt.Sprintf("%s := $1.F%d_%d\n_ = %s\n", x, i, j, x)
			uses += "_ = " + x + "\n"
			g.vars = append(g.vars, &Var{A: x, G: x, T: ft, Ro: true, Borrow: true})
		}
		_ = gn
		pat := fmt.Sprintf("V%d", i)
		if len(an) > 0 {
			pat += "(" + strings.Join(an, ", ") + ")"
		}
		x := body()
		end()
		a = append(a, s(pat+" => {\n"+uses+"$0\n}", x))
		gs = append(gs, s(fmt.Sprintf("case %d:\n", i)+strings.ReplaceAll(binds, "$1", "SUBJECT")+"$0", x))
	}
	if rest < len(t.Variants) {
		x := body()
		a = append(a, s("_ => {\n$0\n}", x))
		gs = append(gs, s("default:\n$0", x))
	}
	return a, gs
}

// subst writes the subject's Go spelling into the bindings of the arms.
func subst(arms []*Node, subject string) {
	for _, x := range arms {
		x.G = strings.ReplaceAll(x.G, "SUBJECT", subject)
	}
}

func (g *Gen) matchStmt(b *Node) {
	p, ok := g.enumPlace(b)
	if !ok {
		return
	}
	p.root.frozen++
	defer func() { p.root.frozen-- }()
	a, gs := g.arms(p.t, func() *Node { return g.nested(g.small()) })
	subst(gs, p.n.render(true))
	sep := "\n"
	if g.pct(30) {
		sep = ",\n"
	}
	trail := ""
	if g.pct(30) {
		trail = ","
	}
	b.add(n("match $0 {\n$1"+trail+"\n}", "switch $0.tag {\n$2\n}", p.n, join(sep, a), join("\n", gs)))
}

func (g *Gen) matchExpr(t *Type) *Node {
	e := pick(g, g.enums)
	ps := g.places(e, false)
	if len(ps) == 0 || g.depth > 2 {
		return nil
	}
	p := pick(g, ps)
	p.root.frozen++
	defer func() { p.root.frozen-- }()
	a, gs := g.arms(e, func() *Node { return typed(g.expr(t), t) })
	for _, x := range a {
		x.A = strings.Replace(x.A, "{\n$0\n}", "{\n$0\n}", 1)
	}
	for _, x := range gs {
		x.G = strings.Replace(x.G, "$0", "return $0", 1)
	}
	subst(gs, p.n.render(true))
	return n("(match $0 {\n$1,\n})", "func() "+t.g()+" {\nswitch $0.tag {\n$2\n}\npanic(\"no arm\")\n}()", p.n, join(",\n", a), join("\n", gs))
}

func (g *Gen) listStmt(b *Node) {
	p, ok := g.mutPlace(func(t *Type) bool { return t.K == List })
	if !ok {
		t := listOf(g.elemType())
		_, d := g.decl(t, g.literal(t))
		b.add(d)
		return
	}
	t, e := p.t, p.t.Elem
	// The list is out of sight while its arguments are made.
	hide := func(f func() *Node) *Node {
		p.root.hidden++
		defer func() { p.root.hidden-- }()
		return f()
	}
	val := func() *Node { return hide(func() *Node { return typed(g.expr(e), e) }) }
	num := func() *Node { return hide(func() *Node { return typed(g.expr(tInt), tInt) }) }
	switch g.r.Intn(11) {
	case 0:
		b.add(n("$0.append($1)", "$0 = append($0, $1)", p.n, val()))
	case 1:
		b.add(n("$0 = append($0, $1, $2)", "$0 = append($0, $1, $2)", p.n, val(), val()))
	case 2:
		if !e.copyType() && e.K != String {
			b.add(s("if len($0) > 0 {\n$0[wrap($1, len($0))] = $2\n}", p.n, num(), val()))
			return
		}
		b.add(s("if len($0) > 0 {\n$0[wrap($1, len($0))] = $2\n}", p.n, num(), val()))
	case 3:
		o := optionOf(e)
		x := g.declare(o)
		g.cloned[t.id()] = t
		b.add(n(x.A+" := $0.pop()\n_ = "+x.A, x.G+" := pop(&$0)\n_ = "+x.G, p.n))
	case 4:
		i, d := num(), val()
		x := g.declare(e)
		b.add(n("if len($0) == 0 {\n$0.append($2)\n}\n"+x.A+" := $0.remove(wrap($1, len($0)))\n_ = "+x.A, "if len($0) == 0 {\n$0 = append($0, $2)\n}\n"+x.G+" := remove(&$0, wrap($1, len($0)))\n_ = "+x.G, p.n, i, d))
	case 5:
		b.add(n("$0.insert(wrap($1, len($0) + 1), $2)", "insert(&$0, wrap($1, len($0)+1), $2)", p.n, num(), val()))
	case 6:
		b.add(n("$0.truncate($1 & 3)", "truncate(&$0, $1&3)", p.n, num()))
	case 7:
		b.add(n("if len($0) > 0 {\nswap($0, wrap($1, len($0)), wrap($2, len($0)))\n}", "if len($0) > 0 {\nswap($0, wrap($1, len($0)), wrap($2, len($0)))\n}", p.n, num(), num()))
	case 8:
		b.add(n("$0.reverse()", "slices.Reverse($0)", p.n))
	case 9:
		if e.K == Int || e.K == String {
			b.add(n("$0.sort()", "slices.Sort($0)", p.n))
		}
	case 10:
		g.cloned[t.id()] = t
		src := hide(func() *Node { return g.expr(t) })
		b.add(n("$0.extend($1)", "$0 = append($0, $1...)", p.n, src))
	}
}

func (g *Gen) mapStmt(b *Node) {
	p, ok := g.mutPlace(func(t *Type) bool { return t.K == Map })
	if !ok {
		var ms []*Type
		for _, t := range g.all {
			if t.K == Map {
				ms = append(ms, t)
			}
		}
		t := pick(g, ms)
		_, d := g.decl(t, g.literal(t))
		b.add(d)
		return
	}
	t := p.t
	p.root.hidden++
	val := g.expr(t.Elem)
	num := g.expr(tInt)
	p.root.hidden--
	var key *Node
	if t.Key.K == Int {
		key = s("($0 & 7)", typed(num, tInt))
	} else {
		key = g.mapKeyLit(t.Key, g.r.Intn(8))
	}
	switch g.r.Intn(4) {
	case 0:
		b.add(s("$0[$1] = $2", p.n, key, val))
	case 1:
		if t.Elem.K == Int || t.Elem.K == Float || t.Elem.K == String {
			b.add(s("$0[$1] += $2", p.n, key, val))
		}
	case 2:
		b.add(n("_ = $0.remove($1)", "delete($0, $1)", p.n, key))
	case 3:
		g.cloned[t.Elem.id()] = t.Elem
		x := g.declare(t.Elem)
		gs := "getOr($0, $1, $2)"
		if !t.Elem.shallow() {
			gs = "clone_" + t.Elem.id() + "(getOr($0, $1, $2))"
		}
		as := "$0.get_or($1, $2).clone()"
		b.add(n(x.A+" := "+as+"\n_ = "+x.A, x.G+" := "+gs+"\n_ = "+x.G, p.n, key, val))
	}
}

func (g *Gen) windowStmt(b *Node) {
	var ls []*Type
	for _, v := range g.visible(func(v *Var) bool { return v.T.K == List && v.T.Elem.K == Int }) {
		ls = append(ls, v.T)
	}
	if len(ls) == 0 {
		return
	}
	p := pick(g, g.places(pick(g, ls), false))
	i, j := typed(g.expr(tInt), tInt), typed(g.expr(tInt), tInt)
	e := p.t.Elem
	b.add(n("fmt.Println(total["+e.a()+"]($0[lo($1, len($0)):hi($1, $2, len($0))]), $0[lo($2, len($0)):])",
		"fmt.Println(total["+e.g()+"]($0[lo($1, len($0)):hi($1, $2, len($0))]), $0[lo($2, len($0)):])", p.n, i, j))
}

func (g *Gen) ifSome(b *Node) {
	var os []*Type
	for _, v := range g.visible(func(v *Var) bool { return v.T.K == Option }) {
		os = append(os, v.T)
	}
	if len(os) == 0 {
		return
	}
	p := pick(g, g.places(pick(g, os), false))
	x := g.name("b")
	p.root.frozen++
	defer func() { p.root.frozen-- }()
	end := g.scope()
	g.vars = append(g.vars, &Var{A: x, G: x, T: p.t.Elem, Ro: true, Borrow: true})
	then := g.nested(g.small())
	end()
	b.add(n("if Some("+x+") := $0 {\n_ = "+x+"\n$1} else {\n$2}", "if $0.Ok {\n"+x+" := $0.V\n_ = "+x+"\n$1} else {\n$2}", p.n, then, g.nested(g.small())))
}

// closureBlock declares a closure that reads what is around it and changes one
// variable of its own, and calls it directly and through a function value.
func (g *Gen) closureBlock(b *Node) {
	t := pick(g, intTypes)
	if g.pct(25) {
		t = pick(g, []*Type{tF64, tString})
	}
	end := g.scope()
	defer end()
	// Everything around is only read while the closure lives.
	outer := append([]*Var(nil), g.vars...)
	for _, v := range outer {
		v.frozen++
	}
	thaw := func() {
		for _, v := range outer {
			v.frozen--
		}
	}
	defer thaw()
	inner := block()
	acc := g.declare(t)
	inner.add(n(acc.A+" := $0", acc.G+" := $0\n_ = "+acc.G, typed(g.literal(t), t)))
	cl, a := g.name("f"), g.name("a")
	acc.hidden++
	m := g.scope()
	g.vars = append(g.vars, &Var{A: a, G: a, T: t, Ro: true})
	saved, savedRet := g.loops, g.ret
	g.loops, g.ret = nil, nil
	body := g.expr(t)
	res := g.expr(t)
	g.loops, g.ret = saved, savedRet
	m()
	op := "+="
	if t.K == Int {
		op = pick(g, []string{"+=", "^=", "*=", "-="})
	}
	inner.add(n(cl+" := func("+a+" "+t.a()+") "+t.a()+" {\n"+acc.A+" "+op+" "+a+"\n"+acc.A+" "+op+" $0\nreturn $1\n}",
		cl+" := func("+a+" "+t.g()+") "+t.g()+" {\n"+acc.G+" "+op+" "+a+"\n"+acc.G+" "+op+" $0\nreturn $1\n}", body, res))
	for i := g.r.Intn(3); i >= 0; i-- {
		arg := typed(g.expr(t), t)
		if g.pct(40) {
			inner.add(s("fmt.Println(apply["+t.a()+"]("+cl+", $0))", arg))
		} else {
			inner.add(s("fmt.Println("+cl+"($0))", arg))
		}
	}
	acc.hidden--
	inner.add(s("fmt.Println(" + acc.A + ")"))
	// A closure that owns what it captured.
	if g.pct(40) {
		f := g.name("f")
		inner.add(n(f+" := adder["+t.a()+"]($0)", f+" := adder["+t.g()+"]($0)\n_ = "+f, typed(g.expr(t), t)))
		inner.add(s("fmt.Println("+f+"($0), apply["+t.a()+"]("+f+", "+acc.A+"))", typed(g.expr(t), t)))
		if t.Name != t.g() {
			panic("name")
		}
	}
	b.add(s("if true {\n$0}", inner))
}
