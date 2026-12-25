package main

import (
	"fmt"
	"strings"
)

// args makes the arguments of a call. The roots of mut arguments are hidden
// from everything else in the call.
func (g *Gen) args(f *Fn) (out []*Node, ok bool) {
	out = make([]*Node, len(f.Params))
	var hidden []*Var
	defer func() {
		for _, v := range hidden {
			v.hidden--
		}
	}()
	for i, p := range f.Params {
		if !p.Mut {
			continue
		}
		ps := g.places(p.T, true)
		if len(ps) == 0 {
			return nil, false
		}
		x := pick(g, ps)
		x.root.hidden++
		hidden = append(hidden, x.root)
		out[i] = x.n
	}
	for i, p := range f.Params {
		if p.Mut {
			continue
		}
		if !p.Own && g.pct(60) {
			if ps := g.places(p.T, false); len(ps) > 0 {
				x := pick(g, ps)
				out[i] = x.n
				continue
			}
		}
		out[i] = typed(g.expr(p.T), p.T)
	}
	// The receiver must be a variable or a path into one.
	if f.Method && !f.Params[0].Mut {
		ps := g.places(f.Params[0].T, false)
		if len(ps) == 0 {
			return nil, false
		}
		out[0] = pick(g, ps).n
	}
	return out, true
}

func (g *Gen) call(f *Fn) (*Node, bool) {
	args, ok := g.args(f)
	if !ok {
		return nil, false
	}
	// A mut argument is a pointer in Go.
	gargs := make([]*Node, len(args))
	for i, a := range args {
		gargs[i] = a
		if f.Params[i].Mut && !(f.Method && i == 0) {
			gargs[i] = n("$0", "&$0", a)
		}
	}
	if f.Method {
		return s("$0."+f.Name+"($1)", args[0], join(", ", gargs[1:])), true
	}
	return s(f.Name+"($0)", join(", ", gargs)), true
}

// callExpr calls a function that yields t and changes nothing.
func (g *Gen) callExpr(t *Type) *Node {
	if g.inFn && len(g.loops) > 0 {
		return nil
	}
	var c []*Fn
	for _, f := range g.fns {
		if f.Ret != nil && f.Ret.Name == t.Name && !f.mutates() {
			c = append(c, f)
		}
	}
	if len(c) == 0 {
		return nil
	}
	x, ok := g.call(pick(g, c))
	if !ok {
		return nil
	}
	return x
}

func (f *Fn) mutates() bool {
	for _, p := range f.Params {
		if p.Mut {
			return true
		}
	}
	return false
}

func (g *Gen) callStmt(b *Node) {
	if len(g.fns) == 0 || g.inFn && len(g.loops) > 0 {
		return
	}
	f := pick(g, g.fns)
	x, ok := g.call(f)
	if !ok {
		return
	}
	if f.Ret == nil {
		b.add(x)
		return
	}
	switch {
	case f.Ret.K == Result || f.Ret.K == Option:
		v := g.declare(f.Ret)
		v.Ro, v.Borrow = true, true
		b.add(n(v.A+" := $0\nfmt.Println("+v.A+")", v.G+" := $0\nfmt.Println("+v.G+")", x))
	case g.pct(50):
		_, d := g.decl(f.Ret, x)
		b.add(d)
	default:
		b.add(g.show(x, f.Ret))
	}
}

func (g *Gen) tryStmt(b *Node) {
	if g.ret == nil || g.ret.K != Option && g.ret.K != Result || g.inFn && len(g.loops) > 0 {
		return
	}
	var c []*Fn
	for _, f := range g.fns {
		if f.Ret != nil && f.Ret.K == g.ret.K && !f.mutates() {
			c = append(c, f)
		}
	}
	var src *Node
	var et *Type
	if len(c) > 0 && g.pct(75) {
		f := pick(g, c)
		x, ok := g.call(f)
		if !ok {
			return
		}
		src, et = x, f.Ret.Elem
	} else if g.ret.K == Option {
		et = g.scalar()
		src = g.expr(optionOf(et))
	} else {
		return
	}
	x, t := g.declare(et), g.name("t")
	fail := "none[" + g.ret.Elem.g() + "]()"
	if g.ret.K == Result {
		fail = "Res[" + g.ret.Elem.g() + "]{E: " + t + ".E}"
	}
	b.add(n(x.A+" := $0?\n_ = "+x.A, t+" := $0\nif !"+t+".Ok {\nreturn "+fail+"\n}\n"+x.G+" := "+t+".V\n_ = "+x.G, src))
}

// retValue is what a return statement of the current function gives.
func (g *Gen) retValue() *Node {
	t := g.ret
	switch t.K {
	case Option:
		if g.pct(25) {
			return n("none["+t.Elem.a()+"]()", "none["+t.Elem.g()+"]()")
		}
		return n("some["+t.Elem.a()+"]($0)", "some["+t.Elem.g()+"]($0)", typed(g.expr(t.Elem), t.Elem))
	case Result:
		if g.pct(25) {
			g.n++
			return n(fmt.Sprintf("fail[%s](%d, $0)", t.Elem.a(), g.n), fmt.Sprintf("fail[%s](%d, $0)", t.Elem.g(), g.n), g.expr(tInt))
		}
		return n("good["+t.Elem.a()+"]($0)", "good["+t.Elem.g()+"]($0)", typed(g.expr(t.Elem), t.Elem))
	}
	return typed(g.expr(t), t)
}

func (g *Gen) helper(i int) {
	f := &Fn{Name: fmt.Sprintf("h%d", i)}
	switch r := g.r.Intn(10); {
	case r < 2:
		f.Ret = optionOf(g.scalar())
	case r < 4:
		f.Ret = resultOf(g.scalar())
	case r < 5:
		f.Ret = nil
	case r < 7:
		f.Ret = g.anyType()
	default:
		f.Ret = g.scalar()
	}
	np := g.r.Intn(4)
	for j := 0; j < np; j++ {
		p := Param{T: g.anyType()}
		if f.Ret == nil || g.pct(20) {
			p.Mut = g.pct(60) && p.T.K != Option
		}
		if !p.Mut && g.pct(20) && !p.T.copyType() {
			p.Own = true
		}
		f.Params = append(f.Params, p)
	}
	if len(f.Params) > 0 && f.Params[0].T.K == Struct && g.pct(60) {
		f.Method = true
		f.Params[0].Own = false
		f.Name = fmt.Sprintf("m%d", i)
	}
	saved := g.vars
	g.vars, g.inFn, g.ret = nil, true, f.Ret
	var ap, gp []string
	for j, p := range f.Params {
		nm := fmt.Sprintf("p%d", j)
		v := &Var{A: nm, G: nm, T: p.T, Ro: !p.Mut, Borrow: true}
		mode, ptr := "", ""
		if p.Mut {
			mode, ptr = "mut ", "*"
			v.G = "(*" + nm + ")"
			if f.Method && j == 0 {
				// A method's pointer receiver is used like the value.
				v.G = "(*" + nm + ")"
			}
		} else if p.Own {
			mode = "own "
		}
		g.vars = append(g.vars, v)
		ap = append(ap, nm+" "+mode+p.T.a())
		gp = append(gp, nm+" "+ptr+p.T.g())
	}
	body := block()
	for k := 2 + g.r.Intn(5); k > 0; k-- {
		g.stmt(body)
	}
	result, gresult := "", ""
	if f.Ret != nil {
		result, gresult = " "+f.Ret.a(), " "+f.Ret.g()
		body.add(s("return $0", g.retValue()))
	}
	g.vars, g.inFn, g.ret = saved, false, nil
	a, gs := "func "+f.Name+"(", "func "+f.Name+"("
	if f.Method {
		a = "func (" + ap[0] + ") " + f.Name + "("
		gs = "func (" + gp[0] + ") " + f.Name + "("
		ap, gp = ap[1:], gp[1:]
	}
	g.decls = append(g.decls, n(a+strings.Join(ap, ", ")+")"+result+" {\n$0}\n", gs+strings.Join(gp, ", ")+")"+gresult+" {\n$0}\n", body))
	g.fns = append(g.fns, f)
}

// recursive declares a function that calls itself to a bounded depth.
func (g *Gen) recursive(i int) {
	t := pick(g, intTypes)
	op1, op2 := pick(g, []string{"+", "-", "*", "^"}), pick(g, []string{"+", "-", "*", "^", "|"})
	name := fmt.Sprintf("rec%d", i)
	text := func(t string) string {
		return fmt.Sprintf("func %s(n int, a %s, b %s) %s {\nif n <= 0 {\nreturn a %s b\n}\nx := %s(n-1, b, a %s %s(n))\nif n%%3 == 0 {\nreturn x %s %s(n-1, x, a)\n}\nreturn x\n}\n",
			name, t, t, t, op1, name, op2, t, op1, name)
	}
	g.decls = append(g.decls, n(text(t.a()), text(t.g())))
	body := block()
	g.n++
	end := g.scope()
	a, b := typed(g.expr(t), t), typed(g.expr(t), t)
	end()
	body.add(s(fmt.Sprintf("fmt.Println(%s(%d, $0, $1))", name, g.r.Intn(9)), a, b))
	g.decls = append(g.decls, n("func recuse"+fmt.Sprint(i)+"() {\n$0}\n", "func recuse"+fmt.Sprint(i)+"() {\n$0}\n", body))
}

// Program is a generated program.
type Program struct {
	decls *Node // helpers and units
	main  *Node // calls of the units
	probe *Node // a last statement that may panic
	g     *Gen
}

func Generate(seed int64, units int) *Program {
	return GenerateSized(seed, units, 6, 14, units)
}

// GenerateSized is Generate with unitMin to unitMin+unitSpan-1 statements per
// unit, and there are kernels of each kind of kernel. Small units and few
// kernels compile much faster per function.
func GenerateSized(seed int64, units, unitMin, unitSpan, kernels int) *Program {
	g := NewGen(seed)
	g.unitMin, g.unitSpan = unitMin, unitSpan
	g.types()
	for i := 0; i < 7; i++ {
		g.helper(i)
	}
	g.recursive(0)
	main := block(s("recuse0()"))
	for u := 0; u < units; u++ {
		g.vars = nil
		body := block()
		// Start with something to work on.
		for k := 0; k < 4; k++ {
			t := pick(g, g.all)
			_, d := g.decl(t, g.literal(t))
			body.add(d)
		}
		for k := 0; k < 3; k++ {
			t := g.scalar()
			_, d := g.decl(t, g.literal(t))
			body.add(d)
		}
		for k := g.unitMin + g.r.Intn(g.unitSpan); k > 0; k-- {
			g.stmt(body)
		}
		for _, v := range g.vars {
			body.add(g.show(n(v.A, v.G), v.T))
		}
		name := fmt.Sprintf("u%d", u)
		g.decls = append(g.decls, s("func "+name+"() {\n$0}\n", body))
		main.add(s("fmt.Println(\"" + name + "\")\n" + name + "()"))
	}
	g.vars = nil
	for u := 0; u < kernels; u++ {
		name := fmt.Sprintf("k%d", u)
		g.decls = append(g.decls, g.kernel(name, false))
		main.add(sf("%s()", name))
	}
	for u := 0; u < kernels; u++ {
		name := fmt.Sprintf("t%d", u)
		g.decls = append(g.decls, g.tight(name, false))
		main.add(sf("%s()", name))
	}
	probe := g.probe()
	switch q := g.r.Intn(10); {
	case q < 3:
		g.decls = append(g.decls, g.kernel("risky", true))
		probe = s("risky()")
	case q < 8:
		g.decls = append(g.decls, g.tight("risky", true))
		probe = s("risky()")
	}
	return &Program{decls: &Node{Block: true, Stmts: g.decls}, main: main, probe: probe, g: g}
}

// probe is a statement that usually panics.
func (g *Gen) probe() *Node {
	k := g.r.Intn(12)
	switch g.r.Intn(8) {
	case 0:
		return sf("xs := []int{1, 2, 3}\nfmt.Println(\"probe\")\nfmt.Println(xs[lit[int](%d)])", k-3)
	case 1:
		return sf("a := [4]int{1, 2, 3, 4}\nfmt.Println(\"probe\")\nfmt.Println(a[lit[int](%d)])", k-3)
	case 2:
		lo, hi := g.r.Intn(9)-2, g.r.Intn(9)-2
		return sf("xs := []int{1, 2, 3}\nfmt.Println(\"probe\")\nfmt.Println(len(xs[lit[int](%d):lit[int](%d)]))", lo, hi)
	case 3:
		lo, hi := g.r.Intn(9)-2, g.r.Intn(9)-2
		return sf("str := lit[string](\"hello\")\nfmt.Println(\"probe\")\nfmt.Println(len(str[lit[int](%d):lit[int](%d)]))", lo, hi)
	case 4:
		t, op := pick(g, intTypes), pick(g, []string{"/", "%"})
		return n(fmt.Sprintf("fmt.Println(\"probe\")\nfmt.Println(lit[%s](7) %s lit[%s](%d))", t.a(), op, t.a(), k%3),
			fmt.Sprintf("fmt.Println(\"probe\")\nfmt.Println(lit[%s](7) %s lit[%s](%d))", t.g(), op, t.g(), k%3))
	case 5:
		return sf("str := lit[string](\"héllo\")\nfmt.Println(\"probe\")\nfmt.Println(str[lit[int](%d)])", k-2)
	case 6:
		// A panic runs no defers in Alloy, unlike Go.
		return s("panic(\"boom\")")
	}
	return s("fmt.Println(\"end\")")
}
