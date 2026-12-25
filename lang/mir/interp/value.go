package interp

import (
	"github.com/anicoll/alloy/lang/mir"
	"github.com/anicoll/alloy/lang/types"
)

// Values are trees of cells. A cell that holds nil has never been given a
// value, or has been moved from or dropped; reading a scalar out of it is what
// the interpreter is here to catch.
//
//	bool, integers   int64 (bool: 0 or 1)
//	floats           float64
//	struct, tuple,
//	array            *agg
//	enum             *enum
//	String, List,
//	shared &string   header
//	Box, Ref, RawPtr pointer
//	func             closure
//	String as bytes  *inline (keybytes.go)
type value = any

type cell struct{ v value }

// life is one allocation or one local: pointers into it go stale with it.
type life struct {
	dead bool
	heap bool
	what string
}

type pointer struct {
	cells []*cell // nil: the null pointer
	i     int
	life  *life
	str   bool  // a view of a string header as bytes (keybytes.go)
	off   int64 // the byte in it
}

func (p pointer) null() bool { return p.cells == nil }

type header struct {
	data     pointer
	len, cap int64
}

type agg struct{ c []*cell }

type enum struct {
	tag  int
	vars map[int][]*cell
}

type closure struct {
	sym    string
	env    value
	drop   string      // frees a heap environment
	dropOf *types.Type // the value drop_fn[T] gives: drops a T
}

func memberTypes(t *types.Type) []*types.Type {
	if t.Kind == types.Tuple {
		return t.Elems
	}
	out := make([]*types.Type, len(t.Named.Fields))
	for i, f := range t.Named.Fields {
		out[i] = f.Type
	}
	return out
}

// blank is a cell of type t that holds nothing yet.
func blank(t *types.Type) *cell {
	c := &cell{}
	switch t.Kind {
	case types.Struct, types.Tuple:
		ts := memberTypes(t)
		a := &agg{make([]*cell, len(ts))}
		for i, m := range ts {
			a.c[i] = blank(m)
		}
		c.v = a
	case types.Array:
		a := &agg{make([]*cell, t.Len)}
		for i := range a.c {
			a.c[i] = blank(t.Elem)
		}
		c.v = a
	}
	return c
}

// zeroValue is what all-zero bytes of type t mean.
func zeroValue(t *types.Type) value {
	switch t.Kind {
	case types.Float32, types.Float64:
		return float64(0)
	case types.String, types.List:
		return header{}
	case types.Box, types.RawPtr:
		return pointer{}
	case types.Ref:
		if isPair(t) {
			return header{}
		}
		return pointer{}
	case types.Func:
		return closure{}
	case types.Struct, types.Tuple:
		ts := memberTypes(t)
		a := &agg{make([]*cell, len(ts))}
		for i, m := range ts {
			a.c[i] = &cell{zeroValue(m)}
		}
		return a
	case types.Array:
		a := &agg{make([]*cell, t.Len)}
		for i := range a.c {
			a.c[i] = &cell{zeroValue(t.Elem)}
		}
		return a
	case types.Enum:
		e := &enum{vars: map[int][]*cell{}}
		for _, m := range t.Named.Variants[0].Types {
			e.vars[0] = append(e.vars[0], &cell{zeroValue(m)})
		}
		return e
	case types.Void, types.Never:
		return nil
	}
	return int64(0)
}

func isPair(t *types.Type) bool {
	return t.Kind == types.Ref && !t.Mut && (t.Elem.Kind == types.String || t.Elem.Kind == types.List)
}

// clone copies the parts held inline. Pointers and headers are shared.
func clone(v value) value {
	switch v := v.(type) {
	case *agg:
		a := &agg{make([]*cell, len(v.c))}
		for i, c := range v.c {
			a.c[i] = &cell{clone(c.v)}
		}
		return a
	case *enum:
		e := &enum{tag: v.tag, vars: map[int][]*cell{}}
		if cs, ok := v.vars[v.tag]; ok {
			for _, c := range cs {
				e.vars[v.tag] = append(e.vars[v.tag], &cell{clone(c.v)})
			}
		}
		return e
	case *inline:
		in := newInline()
		for i, c := range v.c {
			in.c[i].v = c.v
		}
		return in
	}
	return v
}

// wipe leaves a cell without a value, keeping the shape of what is inline.
func wipe(c *cell) {
	if a, ok := c.v.(*agg); ok {
		for _, m := range a.c {
			wipe(m)
		}
		return
	}
	if in, ok := c.v.(*inline); ok {
		in.kill()
	}
	c.v = nil
}

// operand reads o. A move leaves its place empty.
func (m *machine) operand(f *frame, o mir.Operand) value {
	if o.Kind == mir.OpConst {
		return m.constant(o.Const, o.Type)
	}
	c := m.place(f, o.Place)
	if c.v == nil && !isVoid(o.Type) {
		m.fail("read of %s, which has no value (moved, dropped or never set)", m.name(f, o.Place))
	}
	v := clone(c.v)
	if o.Kind == mir.OpMove {
		wipe(c)
	}
	return v
}

func isVoid(t *types.Type) bool { return t == nil || t.Kind == types.Void || t.Kind == types.Never }

func (m *machine) constant(k any, t *types.Type) value {
	switch k := k.(type) {
	case nil:
		return zeroValue(t)
	case bool:
		return b2i(k)
	case int64:
		if t.IsFloat() {
			return float64(k)
		}
		return wrap(k, t)
	case uint64:
		if t.IsFloat() {
			return float64(k)
		}
		return wrap(int64(k), t)
	case float64:
		if t.Kind == types.Float32 {
			return float64(float32(k))
		}
		return k
	case string:
		h := m.literal(k)
		if isPair(t) {
			h.cap = 0
		}
		return h
	case mir.FnSym:
		return closure{sym: string(k)}
	}
	m.fail("unsupported constant %T", k)
	return nil
}

// literal is a string in read-only data: capacity 0, never freed.
func (m *machine) literal(s string) header {
	if h, ok := m.strings[s]; ok {
		return h
	}
	cells := make([]*cell, len(s))
	for i := range cells {
		cells[i] = &cell{int64(s[i])}
	}
	h := header{data: pointer{cells: cells, life: &life{what: "literal"}}, len: int64(len(s))}
	if len(s) == 0 {
		h.data.cells = []*cell{}
	}
	m.strings[s] = h
	return h
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// wrap cuts an integer to the width of t.
func wrap(v int64, t *types.Type) int64 {
	switch t.Kind {
	case types.Int8:
		return int64(int8(v))
	case types.Int16:
		return int64(int16(v))
	case types.Int32:
		return int64(int32(v))
	case types.Uint8:
		return int64(uint8(v))
	case types.Uint16:
		return int64(uint16(v))
	case types.Uint32:
		return int64(uint32(v))
	case types.Bool:
		return v & 1
	}
	return v
}
