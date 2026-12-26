// Package interp runs MIR and checks ownership as it goes: reading a value that
// was never set or was moved or dropped, dropping or freeing twice, using a
// borrow of something that is gone, and leaking. It is a third opinion beside
// the checker and the sanitizers, for tests; it is slow and leaves out what a
// test program rarely needs (files, the environment, the clock).
package interp

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/types"
)

// Violation is a memory error the program committed.
type Violation struct{ Msg string }

func (v *Violation) Error() string { return "ownership violation: " + v.Msg }

// ErrUnsupported: the program uses something the interpreter lacks.
var ErrUnsupported = errors.New("not supported by the interpreter")

// Result of a run.
type Result struct {
	Stdout string
	Exit   int
}

type exit struct{ code int }

type machine struct {
	p       *mir.Program
	out     bytes.Buffer
	strings map[string]header
	tables  map[int]value
	heap    map[*life]string // live allocations, with where they were made
	steps   int
	limit   int
	depth   int
	sched   scheduler
	trace   []string // the functions being run, for messages
}

// Run interprets p, stopping after limit statements.
func Run(p *mir.Program, limit int) (res Result, err error) {
	m := &machine{p: p, strings: map[string]header{}, tables: map[int]value{}, heap: map[*life]string{}, limit: limit}
	m.sched.init()
	code := 0
	err = m.guard(func() {
		m.sched.main(m, func() {
			if p.Main == nil {
				m.unsupported("no main")
			}
			ret := m.call(p.Main, nil)
			code = m.mainResult(p.Main, ret)
		})
	})
	var ex exit
	if m.sched.exit != nil {
		ex = *m.sched.exit
		code = ex.code
	}
	res = Result{Stdout: m.out.String(), Exit: code}
	if err == nil && m.sched.exit == nil && len(m.heap) > 0 {
		var where []string
		for _, w := range m.heap {
			where = append(where, w)
		}
		err = &Violation{fmt.Sprintf("%d allocations leaked, one made in %s", len(where), minString(where))}
	}
	return res, err
}

func minString(s []string) string {
	min := s[0]
	for _, x := range s {
		if x < min {
			min = x
		}
	}
	return min
}

// guard turns the panics used for control into errors.
func (m *machine) guard(f func()) (err error) {
	defer func() {
		switch r := recover().(type) {
		case nil:
		case *Violation:
			err = r
		case unsupported:
			err = fmt.Errorf("%w: %s", ErrUnsupported, r)
		case exit:
			m.sched.exit = &r
		default:
			err = fmt.Errorf("%w: interpreter: %v in %s", ErrUnsupported, r, strings.Join(m.trace, " > "))
		}
	}()
	f()
	return m.sched.err
}

type unsupported string

func (m *machine) unsupported(format string, a ...any) { panic(unsupported(fmt.Sprintf(format, a...))) }

func (m *machine) fail(format string, a ...any) {
	where := m.trace
	if len(where) > 4 {
		where = where[len(where)-4:]
	}
	panic(&Violation{fmt.Sprintf(format, a...) + " in " + strings.Join(where, " > ")})
}

// die is a panic of the program: exit status 2.
func (m *machine) die(msg string) {
	_ = msg
	panic(exit{2})
}

func (m *machine) mainResult(f *mir.Func, ret *cell) int {
	if isVoid(f.Locals[0].Type) {
		return 0
	}
	n, ok := ret.v.(int64)
	if !ok {
		m.unsupported("main result")
	}
	return int(n)
}

type frame struct {
	f      *mir.Func
	locals []*cell
	lives  []*life
}

func (m *machine) newLocal(fr *frame, i int) {
	fr.locals[i] = blank(fr.f.Locals[i].Type)
	fr.lives[i] = &life{what: fr.f.Locals[i].Name}
}

func (m *machine) name(fr *frame, p mir.Place) string {
	l := fr.f.Locals[p.Local]
	n := l.Name
	if n == "" {
		n = fmt.Sprintf("temporary %d", p.Local)
	}
	for _, j := range p.Proj {
		switch j.Kind {
		case mir.ProjField:
			n += fmt.Sprintf(".%d", j.N)
		case mir.ProjVariant:
			n += fmt.Sprintf(".v%d.%d", j.V, j.N)
		case mir.ProjIndex:
			n += "[i]"
		case mir.ProjDeref:
			n = "*" + n
		}
	}
	return fmt.Sprintf("%s (%s, line %d)", n, l.Type, l.Pos.Line)
}

// call runs f; args become the parameters. It returns the result's cell.
func (m *machine) call(f *mir.Func, args []value) *cell {
	if f.Extern || len(f.Blocks) == 0 {
		return &cell{m.extern(f, args)}
	}
	if m.depth++; m.depth > 4000 {
		m.unsupported("too deep")
	}
	m.trace = append(m.trace, f.Sym)
	fr := &frame{f: f, locals: make([]*cell, len(f.Locals)), lives: make([]*life, len(f.Locals))}
	for i := range f.Locals {
		m.newLocal(fr, i)
	}
	for i, a := range args {
		if a != nil {
			fr.locals[i+1].v = a
		}
	}
	b := f.Blocks[0]
	for {
		for _, s := range b.Stmts {
			if m.steps++; m.steps > m.limit {
				m.unsupported("step limit")
			}
			m.stmt(fr, s)
		}
		if m.steps++; m.steps > m.limit {
			m.unsupported("step limit")
		}
		switch t := b.Term.(type) {
		case *mir.Goto:
			b = t.To
		case *mir.If:
			if m.operand(fr, t.Cond).(int64) != 0 {
				b = t.Then
			} else {
				b = t.Else
			}
		case *mir.Switch:
			x := m.operand(fr, t.X).(int64)
			b = t.Default
			for i, v := range t.Vals {
				if v == x {
					b = t.To[i]
					break
				}
			}
			if b == nil {
				m.fail("switch on %d has no case", x)
			}
		case *mir.Return:
			m.depth--
			if len(m.trace) > 0 {
				m.trace = m.trace[:len(m.trace)-1]
			}
			ret := fr.locals[0]
			for i := range fr.lives {
				if i > 0 {
					fr.lives[i].dead = true
				}
			}
			return ret
		case *mir.Panic:
			m.die(m.str(m.operand(fr, t.Msg)))
		case *mir.Unreachable:
			m.fail("reached unreachable code")
		default:
			m.unsupported("terminator %T", t)
		}
	}
}

// str reads a string or byte list header.
func (m *machine) str(v value) string {
	switch h := v.(type) {
	case header:
		var b []byte
		for i := range h.len {
			b = append(b, byte(m.elem(h.data, i).v.(int64)))
		}
		return string(b)
	case pointer:
		if h.null() {
			return ""
		}
		return m.str(m.deref(h).v)
	}
	m.unsupported("string from %T", v)
	return ""
}

// deref is the cell a pointer points to.
func (m *machine) deref(p pointer) *cell {
	if p.null() {
		m.fail("use of a null pointer")
	}
	if p.life.dead {
		m.fail("use of %s after it is gone", p.what())
	}
	if p.i < 0 || p.i >= len(p.cells) {
		m.fail("access outside %s: element %d of %d", p.what(), p.i, len(p.cells))
	}
	return p.cells[p.i]
}

func (p pointer) what() string {
	if p.life.heap {
		return "heap memory from " + p.life.what
	}
	if p.life.what == "" {
		return "a temporary"
	}
	return "local " + p.life.what
}

func (m *machine) elem(p pointer, i int64) *cell {
	if p.str {
		p = m.text(p)
	}
	p.i += int(i)
	return m.deref(p)
}

// place resolves p to its cell.
func (m *machine) place(fr *frame, p mir.Place) *cell {
	c, _ := m.placeLife(fr, p)
	return c
}

func (m *machine) placeLife(fr *frame, p mir.Place) (*cell, *life) {
	c, l := fr.locals[p.Local], fr.lives[p.Local]
	t := fr.f.Locals[p.Local].Type
	for _, j := range p.Proj {
		switch j.Kind {
		case mir.ProjField:
			switch v := c.v.(type) {
			case *agg:
				c = v.c[j.N]
			case header:
				// The list that __fmt_on makes a __Fmt of: the struct is its
				// one field.
				if j.N != 0 {
					m.fail("field %d of a list, in %s", j.N, m.name(fr, p))
				}
			default:
				m.fail("field of %s, which has no value", m.name(fr, p))
			}
		case mir.ProjVariant:
			e, ok := c.v.(*enum)
			if !ok {
				m.fail("variant of %s, which has no value", m.name(fr, p))
			}
			if e.tag != j.V {
				m.fail("payload of variant %d of %s, which holds variant %d", j.V, m.name(fr, p), e.tag)
			}
			c = m.payload(e, t, j.V)[j.N]
		case mir.ProjIndex:
			i := m.operand(fr, j.Idx).(int64)
			switch v := c.v.(type) {
			case *agg:
				if i < 0 || i >= int64(len(v.c)) {
					m.fail("index %d outside array %s", i, m.name(fr, p))
				}
				c = v.c[i]
			case header:
				if i < 0 || i >= v.len {
					m.fail("index %d outside %s of length %d", i, m.name(fr, p), v.len)
				}
				ep := v.data
				ep.i += int(i)
				c, l = m.deref(ep), ep.life
			default:
				m.fail("index into %s, which has no value", m.name(fr, p))
			}
		case mir.ProjDeref:
			switch v := c.v.(type) {
			case pointer:
				c, l = m.deref(v), v.life
			case header:
				// A shared borrow of a string or list is its own header.
				if !v.data.null() && v.data.life.dead {
					m.fail("use of %s after it is gone", v.data.what())
				}
				c = &cell{header{v.data, v.len, 0}}
			default:
				m.fail("dereference of %s, which has no value", m.name(fr, p))
			}
		}
		t = j.Type
	}
	return c, l
}

func (m *machine) payload(e *enum, t *types.Type, v int) []*cell {
	cs, ok := e.vars[v]
	if !ok {
		for _, x := range t.Named.Variants[v].Types {
			cs = append(cs, blank(x))
		}
		e.vars[v] = cs
	}
	return cs
}

// address is a pointer to the cell of p.
func (m *machine) address(fr *frame, p mir.Place) pointer {
	c, l := m.placeLife(fr, p)
	return pointer{cells: []*cell{c}, life: l}
}

func (m *machine) stmt(fr *frame, s mir.Stmt) {
	switch s := s.(type) {
	case *mir.Assign:
		m.assign(fr, s)
	case *mir.Call:
		m.callStmt(fr, s)
	case *mir.Drop:
		m.drop(fr.f.PlaceType(s.Place), m.place(fr, s.Place), m.name(fr, s.Place))
	case *mir.Forget:
		wipe(fr.locals[s.Local])
	case *mir.StorageDead:
		fr.lives[s.Local].dead = true
		m.newLocal(fr, int(s.Local))
	case *mir.BoundsCheck:
		i, n := m.operand(fr, s.Idx).(int64), m.operand(fr, s.Len).(int64)
		if uint64(i) > uint64(n) || !s.Slice && i == n {
			m.die("index out of range")
		}
	case *mir.NonZero:
		if m.operand(fr, s.X).(int64) == 0 {
			m.die("integer divide by zero")
		}
	case *mir.Hold, *mir.Keep:
	default:
		m.unsupported("statement %T", s)
	}
}

func (m *machine) set(fr *frame, p mir.Place, v value) {
	if isVoid(fr.f.PlaceType(p)) {
		return
	}
	c := m.place(fr, p)
	put(c, v)
}

// drop runs the drop glue of a value of type t.
func (m *machine) drop(t *types.Type, c *cell, what string) {
	if isVoid(t) || !t.NeedsDrop() {
		return
	}
	if c.v == nil {
		m.fail("drop of %s, which has no value (moved or dropped before)", what)
	}
	switch t.Kind {
	case types.String, types.List:
		h, ok := c.v.(header)
		if !ok {
			if _, ok := c.v.(*inline); ok {
				m.fail("drop of %s, whose bytes are the text of a key and not a string", what)
			}
			m.unsupported("list %T", c.v)
		}
		// The elements go whatever the capacity: a list the optimiser put in
		// the frame has none.
		if t.Kind == types.List && !isVoid(t.Elem) && t.Elem.NeedsDrop() {
			for i := range h.len {
				m.drop(t.Elem, m.elem(h.data, i), what+" element")
			}
		}
		if h.cap > 0 {
			if h.data.null() || h.data.i != 0 {
				m.fail("free of a pointer that is not an allocation: %s", what)
			}
			if h.data.life.dead {
				m.fail("double free of %s", what)
			}
			m.free(h.data, what)
		}
	case types.Box:
		p := c.v.(pointer)
		if !p.null() {
			if !isVoid(t.Elem) {
				m.drop(t.Elem, m.deref(p), what+" box")
			}
			m.free(p, what)
		}
	case types.Array:
		for _, x := range c.v.(*agg).c {
			m.drop(t.Elem, x, what+" element")
		}
	case types.Struct, types.Tuple:
		a := c.v.(*agg)
		if t.Kind == types.Struct && t.Named.Iface {
			m.dropIface(a, what)
			break
		}
		if t.Named != nil && t.Named.DropFn != "" {
			m.dropMethod(t, c)
		}
		for i, x := range memberTypes(t) {
			m.drop(x, a.c[i], what+"."+fmt.Sprint(i))
		}
	case types.Enum:
		e := c.v.(*enum)
		if t.Named.DropFn != "" {
			m.dropMethod(t, c)
		}
		for i, x := range t.Named.Variants[e.tag].Types {
			if !isVoid(x) && x.NeedsDrop() {
				m.drop(x, m.payload(e, t, e.tag)[i], what+" payload")
			}
		}
	case types.Func:
		f := c.v.(closure)
		if f.drop != "" {
			m.call(m.fn(f.drop), []value{f.env})
		}
	}
	wipe(c)
}

func (m *machine) fn(sym string) *mir.Func {
	f := m.p.BySym[sym]
	if f == nil {
		m.unsupported("function %s", sym)
	}
	return f
}

func (m *machine) dropMethod(t *types.Type, c *cell) {
	l := &life{what: "value being dropped"}
	m.call(m.fn(t.Named.DropFn), []value{pointer{cells: []*cell{c}, life: l}})
	l.dead = true
}

// dropIface drops an interface value: {data, vtable}.
func (m *machine) dropIface(a *agg, what string) {
	vt, ok := a.c[1].v.(int64)
	if !ok {
		p, isNull := a.c[1].v.(pointer)
		if isNull && p.null() {
			return
		}
		m.fail("drop of %s, which has no vtable", what)
	}
	data := a.c[0].v.(pointer)
	c := m.p.VTables[vt-1].Concrete
	if !isVoid(c) {
		m.drop(c, m.deref(data), what+" behind an interface")
	}
	m.free(data, what)
}

func (m *machine) alloc(n int64, elem *types.Type, where string) pointer {
	if n > 1<<22 {
		m.die("out of memory")
	}
	l := &life{heap: true, what: where}
	cells := make([]*cell, n)
	for i := range cells {
		if elem == nil {
			cells[i] = &cell{}
		} else {
			cells[i] = blank(elem)
		}
	}
	if n > 0 {
		m.heap[l] = where
	}
	return pointer{cells: cells, life: l}
}

func (m *machine) free(p pointer, what string) {
	if p.null() {
		return
	}
	if len(p.cells) == 0 {
		return // the block of size 0
	}
	if !p.life.heap || p.i != 0 {
		m.fail("free of a pointer that is not an allocation: %s", what)
	}
	if p.life.dead {
		m.fail("double free of %s", what)
	}
	p.life.dead = true
	delete(m.heap, p.life)
}

func (m *machine) where() string {
	if len(m.trace) == 0 {
		return "?"
	}
	return m.trace[len(m.trace)-1]
}
