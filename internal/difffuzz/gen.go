package main

import (
	"fmt"
	"math/rand"
	"strings"
)

type Var struct {
	A, G   string
	T      *Type
	Ro     bool // a borrowed parameter or binding: never assigned or passed mut
	frozen int  // borrowed just now
	hidden int  // exclusively borrowed just now: not even readable
	Borrow bool // a pattern binding or borrowed parameter: can't be moved
}

type Param struct {
	T   *Type
	Mut bool
	Own bool
}

type Fn struct {
	Name   string
	Params []Param
	Ret    *Type // nil: no result
	Method bool  // the first parameter is the receiver
}

// Gen builds one random program.
type Gen struct {
	r           *rand.Rand
	vars        []*Var
	structs     []*Type
	enums       []*Type
	all         []*Type // composite types in use
	cloned      map[string]*Type
	dumps       map[string]*Type
	fns         []*Fn
	decls       []*Node
	n           int
	loops       []string // labels of the loops around
	depth       int
	ret         *Type // result of the function being built
	depthBlocks int
	inFn        bool // building a helper, not a unit
	inDefer     bool
	budget      int
	// unitMin and unitSpan bound the statements of a unit.
	unitMin, unitSpan int
}

func NewGen(seed int64) *Gen {
	return &Gen{r: rand.New(rand.NewSource(seed)), unitMin: 6, unitSpan: 14, cloned: map[string]*Type{}, dumps: map[string]*Type{}}
}

func (g *Gen) name(p string) string { g.n++; return fmt.Sprintf("%s%d", p, g.n) }
func (g *Gen) pct(p int) bool       { return g.r.Intn(100) < p }

func pick[T any](g *Gen, xs []T) T { return xs[g.r.Intn(len(xs))] }

// ---- types ----

func (g *Gen) scalar() *Type {
	switch r := g.r.Intn(20); {
	case r < 11:
		return pick(g, intTypes)
	case r < 13:
		return tF64
	case r < 15:
		return tF32
	case r < 17:
		return tBool
	}
	return tString
}

// anyType picks a type for a variable.
func (g *Gen) anyType() *Type {
	if g.pct(55) {
		return g.scalar()
	}
	return pick(g, g.all)
}

func (g *Gen) elemType() *Type {
	if g.pct(60) || len(g.structs) == 0 {
		return g.scalar()
	}
	if len(g.enums) > 0 && g.pct(30) {
		return pick(g, g.enums)
	}
	return pick(g, g.structs)
}

func (g *Gen) types() {
	for i := 0; i < 3; i++ {
		t := &Type{K: Struct, Name: fmt.Sprintf("S%d", i)}
		nf := 1 + g.r.Intn(4)
		for j := 0; j < nf; j++ {
			var f *Type
			switch r := g.r.Intn(10); {
			case i > 0 && r == 0:
				f = pick(g, g.structs)
			case r == 1:
				f = listOf(g.elemType())
			case r == 2:
				f = arrayOf(1+g.r.Intn(4), g.elemType())
			case r == 3:
				f = mapOf(pick(g, []*Type{tInt, tString}), g.scalar())
			default:
				f = g.scalar()
			}
			if f.K == List || f.K == Array || f.K == Map {
				g.all = append(g.all, f)
			}
			t.Fields = append(t.Fields, f)
		}
		g.structs = append(g.structs, t)
		g.all = append(g.all, t)
	}
	for i := 0; i < 2; i++ {
		t := &Type{K: Enum, Name: fmt.Sprintf("E%d", i)}
		nv := 2 + g.r.Intn(3)
		for j := 0; j < nv; j++ {
			var v []*Type
			for k := g.r.Intn(3); k > 0; k-- {
				if g.pct(20) {
					v = append(v, pick(g, g.structs))
				} else {
					v = append(v, g.scalar())
				}
			}
			t.Variants = append(t.Variants, v)
		}
		g.enums = append(g.enums, t)
		g.all = append(g.all, t)
	}
	for i := 0; i < 4; i++ {
		g.all = append(g.all, listOf(g.elemType()), arrayOf(1+g.r.Intn(5), g.elemType()))
	}
	g.all = append(g.all, mapOf(tInt, g.scalar()), mapOf(tString, g.scalar()), mapOf(tInt, pick(g, g.structs)),
		listOf(listOf(g.scalar())), arrayOf(3, listOf(tInt)), listOf(arrayOf(2, g.scalar())),
		optionOf(g.scalar()), optionOf(g.elemType()), listOf(tInt), listOf(tString), listOf(intTypes[1]))
}

// ---- variables ----

func (g *Gen) visible(f func(*Var) bool) []*Var {
	var out []*Var
	for _, v := range g.vars {
		if v.hidden == 0 && f(v) {
			out = append(out, v)
		}
	}
	return out
}

func (g *Gen) scope() func() {
	n := len(g.vars)
	return func() { g.vars = g.vars[:n] }
}

func (g *Gen) declare(t *Type) *Var {
	nm := g.name("v")
	v := &Var{A: nm, G: nm, T: t}
	g.vars = append(g.vars, v)
	return v
}

// place is a path to a value of some variable.
type place struct {
	n    *Node
	t    *Type
	root *Var
}

// places lists the paths of type t; mut asks for ones that may be written.
func (g *Gen) places(t *Type, mut bool) []place {
	var out []place
	var walk func(v *Var, nd *Node, have *Type, d int)
	walk = func(v *Var, nd *Node, have *Type, d int) {
		if have.Name == t.Name {
			out = append(out, place{nd, have, v})
		}
		if d > 2 {
			return
		}
		switch have.K {
		case Struct:
			for i, f := range have.Fields {
				walk(v, s(fmt.Sprintf("$0.F%d", i), nd), f, d+1)
			}
		case Array:
			walk(v, s(fmt.Sprintf("$0[%d]", g.r.Intn(have.Len)), nd), have.Elem, d+1)
		}
	}
	for _, v := range g.vars {
		if v.hidden > 0 || mut && (v.Ro || v.frozen > 0) {
			continue
		}
		walk(v, n(v.A, v.G), v.T, 0)
	}
	return out
}

// owned turns a place into a value of its own.
func (g *Gen) owned(nd *Node, t *Type) *Node {
	if t.copyType() {
		return nd
	}
	if t.shallow() {
		if t.K == String {
			return n("$0.clone()", "$0", nd)
		}
		return n("$0.clone()", "$0", nd)
	}
	g.cloned[t.id()] = t
	return n("$0.clone()", "clone_"+t.id()+"($0)", nd)
}

// ---- literals ----

func lit(a, gs string) *Node { return &Node{A: a, G: gs, lit: true} }

func (g *Gen) intValue(t *Type) string {
	var max uint64 = 1<<t.Bits - 1
	if t.Signed {
		max = 1<<(t.Bits-1) - 1
	}
	var v uint64
	neg := false
	switch g.r.Intn(12) {
	case 0:
		v = 0
	case 1:
		v = 1
	case 2:
		v = max
	case 3:
		v = max - uint64(g.r.Intn(3))
	case 4:
		if t.Signed {
			neg, v = true, max+1
		} else {
			v = max/2 + 1
		}
	case 5:
		if t.Signed {
			neg, v = true, 1
		} else {
			v = max - 1
		}
	case 6:
		v = uint64(t.Bits - 1 + g.r.Intn(3))
	case 7:
		v = g.r.Uint64() % (max/2 + 1)
		if g.pct(50) {
			v = max - v
		}
	default:
		v = uint64(g.r.Intn(20))
		neg = t.Signed && g.pct(30)
	}
	if v > max && !neg {
		v = max
	}
	if neg && v != 0 {
		return fmt.Sprintf("-%d", v)
	}
	return fmt.Sprintf("%d", v)
}

var floatLits = []string{"0.0", "1.0", "-1.0", "0.5", "1.5", "-2.5", "3.0", "0.1", "100.25", "1e10", "1e-7", "16777217.0", "9007199254740993.0", "4294967296.5", "1e30", "-123456.789", "2.0"}

var strLits = []string{`""`, `"a"`, `"ab"`, `"hello, world"`, `"héllo"`, `"日本"`, `"a b\tc"`, `"q\"x\\"`, `"\xff\x00z"`, `"  pad  "`, `"%d"`}

func (g *Gen) literal(t *Type) *Node {
	switch t.K {
	case Int:
		v := g.intValue(t)
		return lit(v, v)
	case Float:
		v := pick(g, floatLits)
		return lit(v, v)
	case Bool:
		v := pick(g, []string{"true", "false"})
		return lit(v, v)
	case String:
		v := pick(g, strLits)
		return lit(v, v)
	case List:
		var el []*Node
		for i := g.r.Intn(4); i > 0; i-- {
			el = append(el, g.leaf(t.Elem))
		}
		return n(t.a()+"{$0}", t.g()+"{$0}", join(", ", el))
	case Array:
		var el []*Node
		for i := 0; i < t.Len; i++ {
			el = append(el, g.leaf(t.Elem))
		}
		return n(t.a()+"{$0}", t.g()+"{$0}", join(", ", el))
	case Struct:
		var el []*Node
		for i, f := range t.Fields {
			el = append(el, s(fmt.Sprintf("F%d: $0", i), g.leaf(f)))
		}
		return s(t.Name+"{$0}", join(", ", el))
	case Map:
		var el []*Node
		seen := map[int]bool{}
		for i := g.r.Intn(4); i > 0; i-- {
			k := g.r.Intn(6)
			if !seen[k] {
				seen[k] = true
				el = append(el, s("$0: $1", g.mapKeyLit(t.Key, k), g.leaf(t.Elem)))
			}
		}
		return n(t.a()+"{$0}", t.g()+"{$0}", join(", ", el))
	case Enum:
		v := g.r.Intn(len(t.Variants))
		var args []*Node
		for _, f := range t.Variants[v] {
			args = append(args, g.leaf(f))
		}
		if len(args) == 0 {
			return n(fmt.Sprintf("%s.V%d", t.Name, v), fmt.Sprintf("%s_V%d()", t.Name, v))
		}
		return n(fmt.Sprintf("%s.V%d($0)", t.Name, v), fmt.Sprintf("%s_V%d($0)", t.Name, v), join(", ", args))
	case Option:
		x := g.declOpt(t)
		return x
	}
	panic("literal " + t.Name)
}

// declOpt writes None and Some with their type, so that both compilers know it.
func (g *Gen) declOpt(t *Type) *Node {
	if g.pct(40) {
		return n("none["+t.Elem.a()+"]()", "none["+t.Elem.g()+"]()")
	}
	return n("some["+t.Elem.a()+"]($0)", "some["+t.Elem.g()+"]($0)", g.leaf(t.Elem))
}

func keyName(k int) string { return fmt.Sprintf("%q", string(rune('a'+k))) }

func (g *Gen) mapKeyLit(k *Type, i int) *Node {
	if k.K == String {
		return s(keyName(i))
	}
	return sf("%d", i)
}

// typed wraps a literal so that it is no longer a constant.
func typed(x *Node, t *Type) *Node {
	if !x.lit {
		return x
	}
	return n("lit["+t.a()+"]($0)", "lit["+t.g()+"]($0)", x)
}

// leaf is a value without much inside: a variable or a literal.
func (g *Gen) leaf(t *Type) *Node {
	if g.pct(55) {
		if ps := g.places(t, false); len(ps) > 0 {
			return g.owned(pick(g, ps).n, t)
		}
	}
	if t.K == Struct || t.K == Array || t.K == List {
		if g.depth > 3 {
			return g.literal(t)
		}
		g.depth++
		defer func() { g.depth-- }()
	}
	return g.literal(t)
}

// ---- expressions ----

// expr is an owned value of type t.
func (g *Gen) expr(t *Type) *Node {
	if g.depth >= 3 || g.budget > 4000 {
		return g.leaf(t)
	}
	g.budget++
	g.depth++
	defer func() { g.depth-- }()
	if g.pct(30) {
		return g.leaf(t)
	}
	if g.pct(8) {
		if c := g.callExpr(t); c != nil {
			return c
		}
	}
	if len(g.enums) > 0 && g.pct(4) {
		if m := g.matchExpr(t); m != nil {
			return m
		}
	}
	if g.pct(6) && !g.inDefer {
		if lists := g.places(listOf(t), false); len(lists) > 0 {
			p := pick(g, lists)
			gs := "at[" + t.g() + "]($0, $1, $2)"
			if !t.shallow() {
				g.cloned[t.id()] = t
				gs = "clone_" + t.id() + "(" + gs + ")"
			}
			return n("at["+t.a()+"]($0, $1, $2)", gs, p.n, typed(g.expr(tInt), tInt), typed(g.expr(t), t))
		}
	}
	if g.pct(4) && t.copyType() {
		// A visible side effect, to see the order of evaluation.
		g.n++
		return n(fmt.Sprintf("tick[%s](%d, $0)", t.a(), g.n), fmt.Sprintf("tick[%s](%d, $0)", t.g(), g.n), g.expr(t))
	}
	if g.pct(3) {
		return n("pickOf["+t.a()+"]($0, $1, $2)", "pickOf["+t.g()+"]($0, $1, $2)", g.expr(tBool), g.expr(t), g.expr(t))
	}
	if opts := g.places(optionOf(t), false); len(opts) > 0 && g.pct(30) {
		p := pick(g, opts)
		return s("$0.or($1)", g.owned(p.n, p.t), g.expr(t))
	}
	switch t.K {
	case Int:
		return g.intExpr(t)
	case Float:
		return g.floatExpr(t)
	case Bool:
		return g.boolExpr()
	case String:
		return g.stringExpr()
	case List:
		return g.listExpr(t)
	}
	return g.literal(t)
}

func (g *Gen) pair(t *Type) (*Node, *Node) {
	x, y := g.expr(t), g.expr(t)
	if x.lit && y.lit {
		x = typed(x, t)
	}
	return x, y
}

func (g *Gen) intExpr(t *Type) *Node {
	switch g.r.Intn(16) {
	case 0, 1:
		op := pick(g, []string{"+", "-", "*"})
		x, y := g.pair(t)
		return s("($0 "+op+" $1)", x, y)
	case 2:
		op := pick(g, []string{"&", "|", "^", "&^"})
		x, y := g.pair(t)
		return s("($0 "+op+" $1)", x, y)
	case 3, 4:
		op := pick(g, []string{"/", "%"})
		x := g.expr(t)
		var y *Node
		if g.pct(40) {
			v := g.intValue(t)
			if v == "0" {
				v = "3"
				if t.Signed {
					v = "-1"
				}
			}
			y = lit(v, v)
			x = typed(x, t)
		} else {
			y = n("nz["+t.a()+"]($0)", "nz["+t.g()+"]($0)", g.expr(t))
		}
		return s("($0 "+op+" $1)", x, y)
	case 5, 6:
		op := pick(g, []string{"<<", ">>"})
		x := typed(g.expr(t), t)
		var y *Node
		switch g.r.Intn(3) {
		case 0:
			v := fmt.Sprint(pick(g, []int{0, 1, t.Bits - 1, t.Bits, t.Bits + 1, 63, 64, 65, 200, g.r.Intn(t.Bits)}))
			y = lit(v, v)
		case 1:
			ct := pick(g, intTypes[5:])
			y = typed(g.expr(ct), ct)
		default:
			ct := pick(g, intTypes[:5])
			m := "127"
			if g.pct(50) {
				m = fmt.Sprint(t.Bits*2 - 1)
			}
			y = s("($0 & "+m+")", typed(g.expr(ct), ct))
		}
		return s("($0 "+op+" $1)", x, y)
	case 7:
		op := pick(g, []string{"-", "^"})
		return s("("+op+"$0)", typed(g.expr(t), t))
	case 8:
		from := pick(g, intTypes)
		return n(t.a()+"($0)", t.g()+"($0)", typed(g.expr(from), from))
	case 9:
		from := pick(g, []*Type{tF32, tF64})
		return n("f2i_"+t.a()+"(float64($0))", "f2i_"+t.g()+"(float64($0))", g.expr(from))
	case 10:
		op := pick(g, []string{"min", "max"})
		x, y := g.pair(t)
		return s(op+"($0, $1)", typed(x, t), y)
	case 11:
		if t.Name != "int" {
			return n(t.a()+"($0)", t.g()+"($0)", typed(g.expr(tInt), tInt))
		}
		x := g.seqRef()
		// Go counts an array's length as a constant.
		return s("lit[int](len($0))", x)
	case 12:
		if t.Name == "uint8" {
			if ps := g.places(tString, false); len(ps) > 0 {
				p := pick(g, ps)
				return s("byteAt($0, $1)", p.n, g.expr(tInt))
			}
		}
	}
	op := pick(g, []string{"+", "-", "*", "^"})
	x, y := g.pair(t)
	return s("($0 "+op+" $1)", x, y)
}

// seqRef is something len works on.
func (g *Gen) seqRef() *Node {
	var all []*Type
	for _, v := range g.vars {
		if v.hidden == 0 && (v.T.K == List || v.T.K == Map || v.T.K == Array || v.T.K == String) {
			all = append(all, v.T)
		}
	}
	if len(all) > 0 {
		ps := g.places(pick(g, all), false)
		return pick(g, ps).n
	}
	return typed(g.literal(tString), tString)
}

func (g *Gen) floatExpr(t *Type) *Node {
	switch g.r.Intn(9) {
	case 0, 1, 2:
		op := pick(g, []string{"+", "-", "*", "/"})
		x, y := g.pair(t)
		x = typed(x, t)
		if op == "/" {
			// Go rejects a constant zero divisor.
			y = typed(y, t)
		}
		if op == "*" {
			// Alloy may fuse x*y+z, and does so when it folds constants, also for a
			// CPU without the instruction. It doesn't look into a call for that.
			return n("prod["+t.a()+"]($0, $1)", "($0 * $1)", x, y)
		}
		return s("($0 "+op+" $1)", x, y)
	case 3:
		return s("(-$0)", typed(g.expr(t), t))
	case 4:
		from := pick(g, intTypes)
		return n(t.a()+"($0)", t.g()+"($0)", typed(g.expr(from), from))
	case 5:
		from := tF64
		if t == tF64 {
			from = tF32
		}
		return n(t.a()+"($0)", t.g()+"($0)", typed(g.expr(from), from))
	case 6:
		op := pick(g, []string{"min", "max"})
		x, y := g.pair(t)
		return s(op+"($0, $1)", typed(x, t), y)
	}
	return typed(g.literal(t), t)
}

func (g *Gen) comparableType() *Type {
	if g.pct(12) {
		var c []*Type
		for _, t := range g.all {
			if (t.K == Struct || t.K == Array) && t.comparable() {
				c = append(c, t)
			}
		}
		if len(c) > 0 {
			return pick(g, c)
		}
	}
	return g.scalar()
}

func (g *Gen) boolExpr() *Node {
	switch g.r.Intn(10) {
	case 0, 1, 2, 3:
		t := g.comparableType()
		ops := []string{"==", "!="}
		if t.K == Int || t.K == Float || t.K == String {
			ops = []string{"==", "!=", "<", "<=", ">", ">="}
		}
		x, y := g.pair(t)
		if t.K == Struct || t.K == Array {
			// A literal can't begin an if condition in Go.
			return s("(($0) "+pick(g, ops)+" ($1))", x, y)
		}
		return s("($0 "+pick(g, ops)+" $1)", typed(x, t), y)
	case 4, 5:
		op := pick(g, []string{"&&", "||"})
		x, y := g.expr(tBool), g.expr(tBool)
		if g.pct(50) {
			g.n++
			x = s(fmt.Sprintf("tick[bool](%d, $0)", g.n), x)
			g.n++
			y = s(fmt.Sprintf("tick[bool](%d, $0)", g.n), y)
		}
		return s("($0 "+op+" $1)", typed(x, tBool), y)
	case 6:
		return s("(!$0)", typed(g.expr(tBool), tBool))
	case 7:
		var ms []*Type
		for _, v := range g.vars {
			if v.hidden == 0 && v.T.K == Map {
				ms = append(ms, v.T)
			}
		}
		if len(ms) > 0 {
			mt := pick(g, ms)
			p := pick(g, g.places(mt, false))
			return n("$0.has($1)", "has($0, $1)", p.n, g.mapKeyLit(mt.Key, g.r.Intn(6)))
		}
	}
	return typed(g.literal(tBool), tBool)
}

func (g *Gen) stringExpr() *Node {
	switch g.r.Intn(10) {
	case 0, 1:
		x, y := g.pair(tString)
		return s("($0 + $1)", typed(x, tString), y)
	case 2:
		if ps := g.places(tString, false); len(ps) > 0 {
			p := pick(g, ps)
			a, b := g.expr(tInt), g.expr(tInt)
			return n("$0[lo($1, len($0)):hi($1, $2, len($0))].clone()", "$0[lo($1, len($0)):hi($1, $2, len($0))]", p.n, a, b)
		}
	case 3:
		return n("string(rune($0))", "string(rune($0))", s("($0 & 0x7f)", typed(g.expr(tInt), tInt)))
	case 4:
		f, a := g.formatOne()
		return n("fmt.Sprintf("+f+", $0)", "fmt.Sprintf("+f+", $0)", a)
	case 5:
		if ps := g.places(listOf(tString), false); len(ps) > 0 {
			return n(`$0.join($1)`, `strings.Join($0, $1)`, pick(g, ps).n, typed(g.literal(tString), tString))
		}
	case 6:
		return s("string([]byte($0))", typed(g.expr(tString), tString))
	}
	return typed(g.literal(tString), tString)
}

func (g *Gen) listExpr(t *Type) *Node {
	switch g.r.Intn(5) {
	case 0:
		if ps := g.places(t, false); len(ps) > 0 {
			p := pick(g, ps)
			g.cloned[t.id()] = t
			return n("$0[lo($1, len($0)):hi($1, $2, len($0))].clone()", "clone_"+t.id()+"($0[lo($1, len($0)):hi($1, $2, len($0))])", p.n, g.expr(tInt), g.expr(tInt))
		}
	case 1:
		if isScalar(t.Elem) {
			return n("make("+t.a()+", $0)", "make("+t.g()+", $0)", sf("%d", g.r.Intn(5)))
		}
	}
	return g.literal(t)
}

// ---- formatting ----

// formatOne is a verb with flags and a value for it.
func (g *Gen) formatOne() (string, *Node) {
	t := g.scalar()
	f, a := g.verb(t)
	return fmt.Sprintf("%q", f), a
}

func (g *Gen) verb(t *Type) (string, *Node) {
	flags := ""
	width := ""
	if g.pct(50) {
		width = fmt.Sprint(g.r.Intn(12) + 1)
		if g.pct(30) {
			flags += "-"
		} else if g.pct(30) && t.K != String && t.K != Bool {
			flags += "0"
		}
	}
	a := typed(g.expr(t), t)
	var v string
	prec := ""
	// Go's %q escapes what Unicode calls unprintable; Alloy only ASCII and C1.
	switch t.K {
	case Int:
		v = pick(g, []string{"v", "d", "d", "x", "X", "o", "b"})
		if g.pct(15) {
			flags += "+"
		}
		if (v == "x" || v == "X" || v == "o") && g.pct(30) {
			flags += "#"
		}
		if g.pct(10) {
			prec = "." + fmt.Sprint(g.r.Intn(6))
		}
		if g.pct(8) {
			v, flags, prec = pick(g, []string{"c", "q", "U"}), strings.ReplaceAll(strings.ReplaceAll(flags, "0", ""), "#", ""), ""
			a = s("($0 & 0x7f)", a)
			if t.Bits == 8 && t.Signed {
				a = s("($0 & 0x7f)", typed(g.expr(t), t))
			}
		}
	case Float:
		v = pick(g, []string{"v", "g", "f", "e"})
		if g.pct(50) && v != "v" {
			prec = "." + fmt.Sprint(g.r.Intn(8))
		}
		if g.pct(15) {
			flags += "+"
		}
	case String:
		v = pick(g, []string{"v", "s", "q"})
		if g.pct(30) && v == "s" {
			prec = "." + fmt.Sprint(g.r.Intn(6))
		}
	case Bool:
		v = pick(g, []string{"v", "t"})
	}
	return "%" + flags + width + prec + v, a
}
