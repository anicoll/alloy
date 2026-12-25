// Command ownfuzz generates programs that move, borrow, capture, contain and
// share owned values, together with what they must print. Whatever the compiler
// accepts has to run clean under the sanitizers, without a leak, and print
// that. Mutated copies, many of them invalid, must either be rejected or run
// clean too.
package main

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
)

type kind int

const (
	kVec   kind = iota // []int
	kNest              // [][]int
	kRec               // Rec
	kRecs              // []Rec
	kMap               // map[string][]int
	kOpt               // Option[[]int]
	kNoisy             // Noisy, which has a drop method
	kBag               // []Noisy
	kFns               // []func() int, owning closures
	kEnum              // E
	kStr               // string
	nKinds
)

var typeName = [nKinds]string{"[]int", "[][]int", "Rec", "[]Rec", "map[string][]int", "Option[[]int]", "Noisy", "[]Noisy", "[]func() int", "E", "string"}

// The values of the model.
type rec struct {
	name string
	vals []int
}

type noisy struct {
	id int
	v  []int
}

type clo struct {
	held []int
	more []int
}

// call runs the body every owning closure of the program has.
func (c *clo) call() int {
	if len(c.held) < 12 {
		c.held = append(c.held, len(c.held))
	}
	return sum(c.held) + sum(c.more)
}

type enum struct {
	tag int // 0 A(vec), 1 B(rec), 2 C
	vec []int
	rec rec
}

func sum(x []int) int {
	t := 0
	for i, v := range x {
		t += v * (i + 1)
	}
	return t
}

func clone(v any) any {
	switch v := v.(type) {
	case []int:
		return slices.Clone(v)
	case [][]int:
		out := make([][]int, len(v))
		for i := range v {
			out[i] = slices.Clone(v[i])
		}
		return out
	case rec:
		return rec{v.name, slices.Clone(v.vals)}
	case []rec:
		out := make([]rec, len(v))
		for i := range v {
			out[i] = clone(v[i]).(rec)
		}
		return out
	case map[string][]int:
		out := map[string][]int{}
		for k, x := range v {
			out[k] = slices.Clone(x)
		}
		return out
	case *[]int:
		if v == nil {
			return (*[]int)(nil)
		}
		x := slices.Clone(*v)
		return &x
	case enum:
		return enum{v.tag, slices.Clone(v.vec), clone(v.rec).(rec)}
	case string:
		return v
	}
	panic(fmt.Sprintf("clone %T", v))
}

// show is what an int summary of a value is, the same as show_T in the program.
func show(v any) int {
	switch v := v.(type) {
	case []int:
		return sum(v)*3 + len(v)
	case [][]int:
		t := len(v)
		for _, x := range v {
			t = t*7 + show(x)
		}
		return t
	case rec:
		return len(v.name)*1000 + show(v.vals)
	case []rec:
		t := len(v)
		for _, x := range v {
			t = t*7 + show(x)
		}
		return t
	case map[string][]int:
		t := len(v)
		for _, k := range []string{"a", "b", "c"} {
			t *= 5
			if x, ok := v[k]; ok {
				t += show(x) + 1
			}
		}
		return t
	case *[]int:
		if v == nil {
			return -1
		}
		return show(*v)
	case enum:
		switch v.tag {
		case 0:
			return show(v.vec)
		case 1:
			return show(v.rec) + 1
		}
		return -2
	case string:
		return len(v)
	case *noisy:
		return v.id*100 + show(v.v)
	case []*noisy:
		t := len(v)
		for _, x := range v {
			t = t*7 + show(x)
		}
		return t
	case []*clo:
		return len(v)
	}
	panic(fmt.Sprintf("show %T", v))
}

// machine runs the model of a program.
type machine struct {
	env   map[*Var]any
	out   []string
	drops []string
	steps int
}

func (m *machine) println(a ...any) { m.out = append(m.out, fmt.Sprintln(a...)) }

type action func(*machine)

// Var is a variable of the generated program.
type Var struct {
	name   string
	k      kind
	moved  bool
	ro     bool // a borrowed binding or parameter: never written or moved
	frozen int  // borrowed: readable
	locked int  // mutably borrowed: untouchable
	depth  int
}

type G struct {
	r        *rand.Rand
	vars     []*Var
	n        int
	depth    int
	loopBase int // variables declared above this depth can't be moved
	lines    []string
	budget   int
}

func (g *G) emit(format string, a ...any) { g.lines = append(g.lines, fmt.Sprintf(format, a...)) }
func (g *G) name(p string) string         { g.n++; return fmt.Sprintf("%s%d", p, g.n) }
func (g *G) pct(p int) bool               { return g.r.Intn(100) < p }

func (g *G) declare(k kind, name string) *Var {
	v := &Var{name: name, k: k, depth: g.depth}
	g.vars = append(g.vars, v)
	// Unused variables are an error, as in Go.
	g.emit("_ = %s", name)
	return v
}

type need int

const (
	read  need = iota
	write      // changed in place
	move       // taken away
)

func (v *Var) allows(n need, loopBase int) bool {
	if v.moved || v.locked > 0 {
		return false
	}
	if n == read {
		return true
	}
	if v.ro || v.frozen > 0 {
		return false
	}
	return n == write || v.depth >= loopBase
}

// pick chooses a variable of kind k usable as asked, or nil.
func (g *G) pick(k kind, n need, not ...*Var) *Var {
	var c []*Var
	for _, v := range g.vars {
		if v.k == k && v.allows(n, g.loopBase) && !slices.Contains(not, v) {
			c = append(c, v)
		}
	}
	if len(c) == 0 {
		return nil
	}
	return c[g.r.Intn(len(c))]
}

func (g *G) ints() (string, []int) {
	var s []string
	var v []int
	for i := g.r.Intn(4); i > 0; i-- {
		x := g.r.Intn(9)
		v = append(v, x)
		s = append(s, fmt.Sprint(x))
	}
	return "[]int{" + strings.Join(s, ", ") + "}", v
}

// literal is a fresh value of kind k: its code and how the model makes it.
func (g *G) literal(k kind) (string, func(*machine) any) {
	switch k {
	case kVec:
		c, v := g.ints()
		return c, func(*machine) any { return slices.Clone(v) }
	case kNest:
		a, x := g.ints()
		b, y := g.ints()
		return fmt.Sprintf("[][]int{%s, %s}", a, b), func(*machine) any { return [][]int{slices.Clone(x), slices.Clone(y)} }
	case kRec:
		c, v := g.ints()
		s := strings.Repeat("n", 1+g.r.Intn(3))
		return fmt.Sprintf("Rec{name: %q.clone(), vals: %s}", s, c), func(*machine) any { return rec{s, slices.Clone(v)} }
	case kRecs:
		a, f := g.literal(kRec)
		return fmt.Sprintf("[]Rec{%s}", a), func(m *machine) any { return []rec{f(m).(rec)} }
	case kMap:
		c, v := g.ints()
		return fmt.Sprintf("map[string][]int{\"a\": %s}", c), func(*machine) any { return map[string][]int{"a": slices.Clone(v)} }
	case kOpt:
		if g.pct(30) {
			return "none_vec()", func(*machine) any { return (*[]int)(nil) }
		}
		c, v := g.ints()
		return "Some(" + c + ")", func(*machine) any { x := slices.Clone(v); return &x }
	case kNoisy:
		g.n++
		id := g.n
		c, v := g.ints()
		return fmt.Sprintf("Noisy{id: %d, v: %s}", id, c), func(m *machine) any {
			m.drops = append(m.drops, fmt.Sprintf("drop %d\n", id))
			return &noisy{id, slices.Clone(v)}
		}
	case kBag:
		a, f := g.literal(kNoisy)
		return fmt.Sprintf("[]Noisy{%s}", a), func(m *machine) any { return []*noisy{f(m).(*noisy)} }
	case kFns:
		return "[]func() int{}", func(*machine) any { return []*clo(nil) }
	case kEnum:
		switch g.r.Intn(3) {
		case 0:
			c, v := g.ints()
			return "E.A(" + c + ")", func(*machine) any { return enum{tag: 0, vec: slices.Clone(v)} }
		case 1:
			c, f := g.literal(kRec)
			return "E.B(" + c + ")", func(m *machine) any { return enum{tag: 1, rec: f(m).(rec)} }
		}
		return "E.C", func(*machine) any { return enum{tag: 2} }
	case kStr:
		s := strings.Repeat("s", g.r.Intn(4))
		return fmt.Sprintf("%q.clone()", s), func(*machine) any { return s }
	}
	panic("literal")
}

func (g *G) fresh(k kind) action {
	c, f := g.literal(k)
	nm := g.name("v")
	g.emit("%s := %s", nm, c)
	v := g.declare(k, nm)
	return func(m *machine) { m.env[v] = f(m) }
}

func (g *G) printVar(v *Var) action {
	g.emit("fmt.Println(\"%s\", show%d(%s))", v.name, v.k, v.name)
	return func(m *machine) { m.println(v.name, show(m.env[v])) }
}

// block generates count statements in a scope of their own.
func (g *G) block(count int) action {
	g.depth++
	n := len(g.vars)
	moved := make([]bool, n)
	for i, v := range g.vars {
		moved[i] = v.moved
	}
	var list []action
	for i := 0; i < count; i++ {
		if x := g.stmt(); x != nil {
			list = append(list, x)
		}
	}
	// What is left is looked at before it goes.
	for _, v := range g.vars[n:] {
		if v.allows(read, 0) && g.pct(40) {
			list = append(list, g.printVar(v))
		}
	}
	g.vars = g.vars[:n]
	g.depth--
	// To the compiler the block may not run at all.
	for i, v := range g.vars {
		v.moved = v.moved || moved[i]
	}
	return func(m *machine) {
		for _, x := range list {
			x(m)
		}
	}
}

func (g *G) count() int { return 1 + g.r.Intn(4) }

// guard freezes or locks variables for the length of a region.
func freeze(vs ...*Var) func() {
	for _, v := range vs {
		v.frozen++
	}
	return func() {
		for _, v := range vs {
			v.frozen--
		}
	}
}

func lock(v *Var) func() {
	v.locked++
	return func() { v.locked-- }
}

// region opens "if always() {", so that what is declared in it, borrows
// included, ends with it.
func (g *G) region(f func() []action) action {
	return g.within("if always() {", f)
}

// within is a region with its own opening line.
func (g *G) within(open string, f func() []action) action {
	g.emit("%s", open)
	g.depth++
	n := len(g.vars)
	list := f()
	g.vars = g.vars[:n]
	g.depth--
	g.emit("}")
	return func(m *machine) {
		for _, x := range list {
			x(m)
		}
	}
}

func (g *G) stmt() action {
	if g.budget <= 0 {
		return nil
	}
	g.budget--
	for try := 0; try < 20; try++ {
		f := stmts[g.r.Intn(len(stmts))]
		if g.depth > 3 && f.nests {
			continue
		}
		if x := f.gen(g); x != nil {
			return x
		}
	}
	return nil
}
