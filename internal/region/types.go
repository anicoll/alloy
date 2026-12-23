package region

import (
	gotypes "go/types"

	"github.com/anicoll/alloy/internal/flow"
)

// maxPairs is how many pairs of parts compatible looks at. Two structs with more
// than 256 different types each are taken to match, which only adds references.
const maxPairs = 1 << 16

// typeCache remembers what compatible found out.
type typeCache map[typePair]bool

type typePair struct {
	node, val gotypes.Type
	through   bool
}

// refersTo reports whether a value of type t can have a reference to what n stands
// for. For memory of others that is all that can be loaded through it as well, which
// has types of its own.
func (c typeCache) refersTo(t gotypes.Type, n *node) bool { return c.compatible(n.typ, t, n.external) }

// compatible reports whether a value of type t can have a reference to a node
// whose own references have the type nodeTyp. Go's type system keeps unrelated
// types apart, but a pointer or a slice may refer to a part of the node, and a
// struct holds references of several types. Interfaces, functions and unknown
// types match everything, and so does what went through unsafe. With through the node
// stands for all that can be loaded through it, too.
func (c typeCache) compatible(nodeTyp, t gotypes.Type, through bool) bool {
	if nodeTyp == nil || t == nil {
		return true
	}
	k := typePair{nodeTyp, t, through}
	ok, known := c[k]
	if !known {
		ok = anyMatches(parts(nodeTyp, through), parts(t, false))
		c[k] = ok
	}
	return ok
}

func anyMatches(as, bs []gotypes.Type) bool {
	if len(as)*len(bs) > maxPairs {
		return true
	}
	for _, a := range as {
		for _, b := range bs {
			if matches(a, b) {
				return true
			}
		}
	}
	return false
}

// matches is compatible for the types themselves, not for their parts.
func matches(nodeTyp, t gotypes.Type) bool {
	au, bu := nodeTyp.Underlying(), t.Underlying()
	switch au.(type) {
	case *gotypes.Interface:
		return true
	case *gotypes.Map, *gotypes.Chan:
		// Nothing but the map or the channel itself refers to its storage.
		if _, ok := bu.(*gotypes.Pointer); ok {
			return false
		}
	}
	if isUnsafePointer(nodeTyp) || isUnsafePointer(t) {
		return true
	}
	switch b := bu.(type) {
	case *gotypes.Interface, *gotypes.Signature:
		return true
	case *gotypes.Pointer:
		arr, ok := b.Elem().Underlying().(*gotypes.Array)
		return flow.MayHold(nodeTyp, b.Elem()) || ok && flow.MayHold(nodeTyp, arr.Elem()) // converted from a slice
	case *gotypes.Slice:
		return flow.MayHold(nodeTyp, b.Elem())
	}
	return gotypes.IdenticalIgnoreTags(au, bu)
}

var anyType = gotypes.Universe.Lookup("any").Type()

// parts returns t with the types of its fields, elements and components, and of
// theirs, each once however often it occurs. With through the types of what can be
// loaded through a value of type t count, too.
func parts(t gotypes.Type, through bool) []gotypes.Type {
	var out []gotypes.Type
	seen := map[gotypes.Type]bool{}
	var visit func(t gotypes.Type)
	visit = func(t gotypes.Type) {
		if seen[t] {
			return
		}
		seen[t] = true
		out = append(out, t)
		switch u := t.Underlying().(type) {
		case *gotypes.Struct:
			for v := range u.Fields() {
				visit(v.Type())
			}
		case *gotypes.Array:
			visit(u.Elem())
		case *gotypes.Tuple:
			for v := range u.Variables() {
				visit(v.Type())
			}
		}
		if !through {
			return
		}
		switch u := t.Underlying().(type) {
		case *gotypes.Pointer:
			visit(u.Elem())
		case *gotypes.Slice:
			visit(u.Elem())
		case *gotypes.Chan:
			visit(u.Elem())
		case *gotypes.Map:
			visit(u.Key())
			visit(u.Elem())
		case *gotypes.Signature:
			visit(anyType) // what a closure returns
		}
	}
	visit(t)
	return out
}

// canHold reports whether the memory of h has room for a reference to v.
func (fa *funcAnalysis) canHold(h, v *node) bool {
	if h.typ == nil || h.external {
		return true
	}
	fits := func(t gotypes.Type) bool { return trackedType(t) && fa.types.refersTo(t, v) }
	switch u := h.typ.Underlying().(type) {
	case *gotypes.Pointer:
		return fits(u.Elem())
	case *gotypes.Slice:
		return fits(u.Elem())
	case *gotypes.Map:
		return fits(u.Key()) || fits(u.Elem())
	}
	return true
}
