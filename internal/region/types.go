package region

import (
	gotypes "go/types"

	"github.com/anicoll/alloy/internal/flow"
)

// maxPairs is how many pairs of parts compatible looks at. Two structs with more
// than 256 different types each are taken to match, which only adds references.
const maxPairs = 1 << 16

// typeCache remembers what compatible found out.
type typeCache map[[2]gotypes.Type]bool

// compatible reports whether a value of type t can have a reference to a node
// whose own references have the type nodeTyp. Go's type system keeps unrelated
// types apart, but a pointer or a slice may refer to a part of the node, and a
// struct holds references of several types. Interfaces, functions and unknown
// types match everything, and so does what went through unsafe.
func (c typeCache) compatible(nodeTyp, t gotypes.Type) bool {
	if nodeTyp == nil || t == nil {
		return true
	}
	k := [2]gotypes.Type{nodeTyp, t}
	ok, known := c[k]
	if !known {
		ok = compatible(nodeTyp, t)
		c[k] = ok
	}
	return ok
}

func compatible(nodeTyp, t gotypes.Type) bool {
	as, bs := parts(nodeTyp), parts(t)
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

// parts returns t with the types of its fields, elements and components, and of
// theirs, each once however often it occurs.
func parts(t gotypes.Type) []gotypes.Type {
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
	}
	visit(t)
	return out
}

// canHold reports whether the memory of h has room for a reference to v.
func (fa *funcAnalysis) canHold(h, v *node) bool {
	if h.typ == nil || h.external {
		return true
	}
	fits := func(t gotypes.Type) bool { return trackedType(t) && fa.types.compatible(v.typ, t) }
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
