package codegen

import (
	"fmt"
	"strings"

	"github.com/anicoll/alloy/lang/types"
)

// Data layout, as in docs/CONTRACTS.md.

type layout struct {
	ll          string // LLVM type in memory; "" for void
	size, align int64
	// Enum only.
	niche   bool
	empty   int // niche: the variant that is null
	full    int // niche: the variant holding the pointer
	tag     string
	tagSize int64
}

func isVoid(t *types.Type) bool { return t == nil || t.Kind == types.Void || t.Kind == types.Never }

// isPair reports a shared Ref of a String or List: {ptr, len}.
func isPair(t *types.Type) bool {
	return t.Kind == types.Ref && !t.Mut && (t.Elem.Kind == types.String || t.Elem.Kind == types.List)
}

const (
	pairTy   = "{ ptr, i64 }"
	headerTy = "{ ptr, i64, i64 }"
	funcTy   = "{ ptr, ptr, ptr }"
)

// isScalar reports types that live in one register.
func (g *gen) isScalar(t *types.Type) bool {
	switch t.Kind {
	case types.Bool, types.Int8, types.Int16, types.Int32, types.Int64, types.Uint8, types.Uint16,
		types.Uint32, types.Uint64, types.Float32, types.Float64, types.Box, types.RawPtr:
		return true
	case types.Ref:
		return !isPair(t)
	case types.Enum:
		return g.layoutOf(t).niche
	}
	return false
}

func alignUp(n, a int64) int64 {
	if a <= 1 {
		return n
	}
	return (n + a - 1) / a * a
}

// ty is the memory type; regTy differs only for bool.
func (g *gen) ty(t *types.Type) string { return g.layoutOf(t).ll }

func (g *gen) regTy(t *types.Type) string {
	if isVoid(t) {
		return "void"
	}
	if t.Kind == types.Bool {
		return "i1"
	}
	return g.ty(t)
}

func (g *gen) size(t *types.Type) int64 { return g.layoutOf(t).size }
func (g *gen) alignOf(t *types.Type) int64 {
	if a := g.layoutOf(t).align; a > 0 {
		return a
	}
	return 1
}

// fieldsOf lays out a list of types as an LLVM struct, skipping voids.
func (g *gen) fieldsOf(ts []*types.Type) (body string, size, align int64) {
	var parts []string
	align = 1
	for _, t := range ts {
		if isVoid(t) {
			continue
		}
		l := g.layoutOf(t)
		parts = append(parts, l.ll)
		size = alignUp(size, l.align) + l.size
		align = max(align, l.align)
	}
	if len(parts) == 0 {
		return "{}", 0, 1
	}
	return "{ " + strings.Join(parts, ", ") + " }", alignUp(size, align), align
}

// fieldIndex maps a source field number to the LLVM one.
func fieldIndex(ts []*types.Type, n int) int {
	k := 0
	for _, t := range ts[:n] {
		if !isVoid(t) {
			k++
		}
	}
	return k
}

func memberTypes(t *types.Type) []*types.Type {
	if t.Kind == types.Tuple {
		return t.Elems
	}
	var ts []*types.Type
	for _, f := range t.Named.Fields {
		ts = append(ts, f.Type)
	}
	return ts
}

func nonVoid(ts []*types.Type) []*types.Type {
	var r []*types.Type
	for _, t := range ts {
		if !isVoid(t) {
			r = append(r, t)
		}
	}
	return r
}

func (g *gen) layoutOf(t *types.Type) *layout {
	if l, ok := g.layouts[t]; ok {
		return l
	}
	l := &layout{}
	g.layouts[t] = l
	set := func(ll string, size, align int64) { l.ll, l.size, l.align = ll, size, align }
	switch t.Kind {
	case types.Void, types.Never:
		set("", 0, 1)
	case types.Bool, types.Int8, types.Uint8:
		set("i8", 1, 1)
	case types.Int16, types.Uint16:
		set("i16", 2, 2)
	case types.Int32, types.Uint32:
		set("i32", 4, 4)
	case types.Int64, types.Uint64:
		set("i64", 8, 8)
	case types.Float32:
		set("float", 4, 4)
	case types.Float64:
		set("double", 8, 8)
	case types.String, types.List:
		set(headerTy, 24, 8)
	case types.Box, types.RawPtr:
		set("ptr", 8, 8)
	case types.Ref:
		if isPair(t) {
			set(pairTy, 16, 8)
		} else {
			set("ptr", 8, 8)
		}
	case types.Func:
		set(funcTy, 24, 8)
	case types.Array:
		e := g.layoutOf(t.Elem)
		if isVoid(t.Elem) {
			set("[0 x i8]", 0, 1)
		} else {
			set(fmt.Sprintf("[%d x %s]", t.Len, e.ll), t.Len*e.size, e.align)
		}
	case types.Tuple:
		set(g.fieldsOf(t.Elems))
	case types.Struct:
		name := "%" + quote("T."+t.Named.Name)
		l.ll = name // set first: recursive types go through pointers
		body, size, align := g.fieldsOf(memberTypes(t))
		set(name, size, align)
		g.typeDefs = append(g.typeDefs, name+" = type "+body)
	case types.Enum:
		g.enumLayout(t, l)
	default:
		panic("codegen: no layout for " + t.String())
	}
	return l
}

// neverNull reports a type that is one pointer other than null: a Box, a borrow
// that is a single pointer, or a struct of just that.
func neverNull(t *types.Type) bool {
	switch t.Kind {
	case types.Box:
		return true
	case types.Ref:
		return !isPair(t)
	case types.Struct:
		ts := nonVoid(memberTypes(t))
		return len(ts) == 1 && neverNull(ts[0])
	}
	return false
}

func (g *gen) enumLayout(t *types.Type, l *layout) {
	vs := t.Named.Variants
	if len(vs) == 2 {
		for i, v := range vs {
			o := nonVoid(vs[1-i].Types)
			p := nonVoid(v.Types)
			if len(p) == 0 && len(o) == 1 && neverNull(o[0]) {
				l.ll, l.size, l.align = "ptr", 8, 8
				l.niche, l.empty, l.full = true, i, 1-i
				return
			}
		}
	}
	switch {
	case len(vs) <= 1<<8:
		l.tag, l.tagSize = "i8", 1
	case len(vs) <= 1<<16:
		l.tag, l.tagSize = "i16", 2
	default:
		l.tag, l.tagSize = "i32", 4
	}
	name := "%" + quote("E."+t.Named.Name)
	l.ll = name
	var psize, palign int64 = 0, 1
	var bodies []string
	for _, v := range vs {
		body, size, align := g.fieldsOf(v.Types)
		if size > 0 {
			bodies = append(bodies, body)
		}
		psize, palign = max(psize, size), max(palign, align)
	}
	def := "{ " + l.tag + " }"
	l.size, l.align = l.tagSize, l.tagSize
	if psize > 0 {
		psize = alignUp(psize, palign)
		same := true
		for _, b := range bodies {
			same = same && b == bodies[0]
		}
		// One payload shape keeps exact types, which SROA likes. Otherwise an
		// integer array, so that a whole-value copy preserves every byte.
		payload := bodies[0]
		if !same {
			payload = fmt.Sprintf("[%d x i%d]", psize/palign, palign*8)
		}
		def = "{ " + l.tag + ", " + payload + " }"
		l.align = max(l.tagSize, palign)
		l.size = alignUp(alignUp(l.tagSize, palign)+psize, l.align)
	}
	g.typeDefs = append(g.typeDefs, name+" = type "+def)
}

// interiorMut reports whether memory of type t may change behind a shared
// borrow: anything holding a RawPtr (Mutex, Atomic, chan, ...), transitively.
func (g *gen) interiorMut(t *types.Type, seen map[*types.Type]bool) bool {
	if seen[t] {
		return false
	}
	seen[t] = true
	var subs []*types.Type
	switch t.Kind {
	case types.RawPtr, types.Func:
		return true
	case types.List, types.Array, types.Box, types.Ref:
		subs = []*types.Type{t.Elem}
	case types.Struct, types.Tuple:
		subs = memberTypes(t)
	case types.Enum:
		for _, v := range t.Named.Variants {
			subs = append(subs, v.Types...)
		}
	}
	for _, s := range subs {
		if g.interiorMut(s, seen) {
			return true
		}
	}
	return false
}
