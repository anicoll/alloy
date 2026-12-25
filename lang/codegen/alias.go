package codegen

import (
	"github.com/anicoll/alloy/lang/hir"
	"github.com/anicoll/alloy/lang/mir"
	"github.com/anicoll/alloy/lang/types"
)

// Alias facts LLVM can't see: storing a number into a list can't change where
// that list, or any other, keeps its elements.
//
// Heap blocks come in two kinds. A "plain" block is the storage of a String or
// of a []T whose T holds no pointer, length or capacity at any depth (numbers,
// bools, and structs, arrays, tuples and enums of those). Everything else that
// holds a header, a Box, a borrow or a func value is not plain. An access known
// to be inside a plain block carries !alias.scope S, one known to be outside
// every plain block carries !noalias S, and LLVM may then reorder the two.
//
// Sound because:
//   - a block's element type is fixed from its allocation to its release: Alloy
//     has no unions of blocks, and std never casts list_ptr to another type
//     (an enum's payload does change type, but an enum that can hold a pointer
//     is never plain, and one that can't is never outside);
//     The one exception is the key field of a string-keyed map entry, which
//     holds a header or, for short keys, the bytes themselves; std writes it
//     only by unmarked copies and stores (std/prelude/strkey.alloy), and reads
//     of both kinds may pass each other;
//   - when the allocator hands the memory out again, everything done to the old
//     block is separated from everything done to the new one by rt_free or
//     rt_realloc, which are opaque calls or, once inlined by LTO, contain a
//     compiler barrier (runtime/alloc.c);
//   - a window over an array makes its elements those of a list, so elements of
//     an array outside plain blocks, and anything holding such an array, are
//     never marked;
//   - accesses whose kind isn't certain (a `mut int` parameter, a raw pointer)
//     carry neither mark.
type blockKind uint8

const (
	unsure blockKind = iota
	inPlain
	outside
)

// plain reports a type without pointers or headers at any depth.
func (g *gen) plain(t *types.Type) bool {
	if p, ok := g.plains[t]; ok {
		return p
	}
	g.plains[t] = false // recursion only goes through pointers
	ok := true
	switch t.Kind {
	case types.String, types.List, types.Box, types.Ref, types.RawPtr, types.Func, types.Void, types.Never:
		ok = false
	case types.Array:
		ok = g.plain(t.Elem)
	case types.Struct, types.Tuple:
		for _, m := range memberTypes(t) {
			ok = ok && (isVoid(m) || g.plain(m))
		}
	case types.Enum:
		for _, v := range t.Named.Variants {
			for _, m := range v.Types {
				ok = ok && (isVoid(m) || g.plain(m))
			}
		}
	default:
		ok = t.IsNumber() || t.Kind == types.Bool
	}
	g.plains[t] = ok
	return ok
}

// elemKind is the kind of block that holds the elements of a List or String.
func (g *gen) elemKind(t *types.Type) blockKind {
	if t.Kind == types.String || t.Kind == types.List && !isVoid(t.Elem) && g.plain(t.Elem) {
		return inPlain
	}
	if t.Kind == types.List {
		return outside
	}
	return unsure
}

// kinds finds, for every Ref and RawPtr local, the kind of block it can point
// into: the meet over all its definitions.
func (e *fn) kinds() {
	const none = 255
	e.points = make([]blockKind, len(e.f.Locals))
	set := make([]blockKind, len(e.f.Locals))
	for i := range set {
		if i > e.f.NParams {
			set[i] = none
		}
	}
	for changed := true; changed; {
		changed = false
		meet := func(l mir.LocalID, k blockKind) {
			if k == none || set[l] == k || set[l] == unsure {
				return
			}
			if set[l] != none {
				k = unsure
			}
			set[l], changed = k, true
		}
		copyOf := func(o mir.Operand) blockKind {
			if o.Kind == mir.OpConst || len(o.Place.Proj) != 0 {
				return unsure
			}
			return set[o.Place.Local]
		}
		for _, b := range e.f.Blocks {
			for _, s := range b.Stmts {
				switch s := s.(type) {
				case *mir.Assign:
					if len(s.Dst.Proj) != 0 {
						continue
					}
					k := unsure
					switch r := s.X.(type) {
					case *mir.Ref:
						k = e.placeKind(r.Place, set)
					case *mir.Use:
						k = copyOf(r.X)
					case *mir.Intrinsic:
						switch r.Op {
						case hir.ListPtr, hir.StrPtr:
							t := r.Args[0].Type
							if t.Kind == types.Ref {
								t = t.Elem
							}
							k = e.g.elemKind(t)
						case hir.PtrAdd:
							k = copyOf(r.Args[0])
						case hir.RefFromPtr, hir.RefMutFromPtr:
							if !isPair(e.f.Locals[s.Dst.Local].Type) {
								k = copyOf(r.Args[0])
							}
						}
					}
					meet(s.Dst.Local, k)
				case *mir.Call:
					if len(s.Dst.Proj) == 0 {
						meet(s.Dst.Local, unsure)
					}
				}
			}
		}
	}
	for i, k := range set {
		if k != none {
			e.points[i] = k
		}
	}
}

// placeKind is the kind of block the storage named by p lies in. points gives
// what each pointer local points into; 255 there means "not known yet".
func (e *fn) placeKind(p mir.Place, points []blockKind) blockKind {
	t := e.f.Locals[p.Local].Type
	k := outside // a frame slot
	for i, j := range p.Proj {
		switch j.Kind {
		case mir.ProjIndex:
			if t.Kind != types.Array {
				k = e.g.elemKind(t)
			} else if k == outside && e.g.plain(t.Elem) {
				k = unsure // a window makes these the elements of a list
			}
		case mir.ProjDeref:
			switch {
			case i == 0:
				k = points[p.Local]
			case t.Kind == types.Box:
				k = outside // a box is its own allocation
			default:
				k = unsure
			}
		}
		t = j.Type
		if k == unsure && !e.g.plain(t) {
			// Memory of a type with pointers in it is never inside a plain block.
			k = outside
		}
	}
	return k
}

// hasArray reports whether memory of type t holds an inline array.
func hasArray(t *types.Type) bool {
	switch t.Kind {
	case types.Array:
		return true
	case types.Struct, types.Tuple:
		for _, m := range memberTypes(t) {
			if !isVoid(m) && hasArray(m) {
				return true
			}
		}
	case types.Enum:
		for _, v := range t.Named.Variants {
			for _, m := range v.Types {
				if !isVoid(m) && hasArray(m) {
					return true
				}
			}
		}
	}
	return false
}

// mark is the metadata for an access of kind k.
func (g *gen) mark(k blockKind) string {
	if k == unsure {
		return ""
	}
	if g.scopeMD == "" {
		dom := g.md("")
		g.meta[len(g.meta)-1] = "distinct !{" + dom + ", !\"alloy\"}"
		sc := g.md("")
		g.meta[len(g.meta)-1] = "distinct !{" + sc + ", " + dom + ", !\"plain blocks\"}"
		g.scopeMD = g.md("!{" + sc + "}")
	}
	if k == inPlain {
		return ", !alias.scope " + g.scopeMD
	}
	return ", !noalias " + g.scopeMD
}

// at is the metadata for reading or writing a value of type t at p.
func (e *fn) at(p string, t *types.Type) string {
	k := e.kind[p]
	switch t.Kind {
	case types.Box, types.Ref, types.RawPtr, types.String, types.List, types.Func:
		k = outside
	}
	return e.g.mark(k)
}
