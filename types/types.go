// Package types holds concrete types. By the time a type exists here all type
// parameters are gone, so two equal types are the same pointer.
package types

import (
	"fmt"
	"strings"
)

type Kind int

const (
	Void  Kind = iota
	Never      // type of return, break, panic(..)
	Bool
	Int8
	Int16
	Int32
	Int64
	Uint8
	Uint16
	Uint32
	Uint64
	Float32
	Float64
	String // owned {ptr, len, cap}; cap 0 = not on the heap
	List   // owned []Elem {ptr, len, cap}; cap 0 = not on the heap
	Array  // [Len]Elem
	Box    // *Elem, owned, never null
	Ref    // &Elem or &mut Elem (Mut)
	RawPtr // rawptr[Elem]
	Struct // Named, Fields
	Enum   // Named, Variants
	Tuple  // Elems
	Func   // Params (already lowered, see below), Result; {code, env, envdrop}
)

// Type is interned by a Universe. Compare with ==.
//
// Func.Params are lowered parameter types: a borrowed parameter of a type that
// moves is Ref(T), a mut parameter is RefMut(T), an own or copy one is T. The
// same holds for the parameter locals of functions in hir and mir, so nothing
// after the checker deals with parameter modes.
//
// int is Int64, uint and uintptr are Uint64, byte is Uint8, rune is Int32 (the
// checker keeps source names for messages only). map, chan, Task, shared,
// Mutex, Atomic, Option, Result and error are ordinary Struct or Enum types
// declared in the prelude.
type Type struct {
	Kind   Kind
	Elem   *Type
	Mut    bool
	Len    int64
	Elems  []*Type // Tuple elements; Func params
	Result *Type   // Func
	Named  *Named  // Struct, Enum
	id     int
	str    string
}

// Named is one instantiation of a struct or enum. Fields and Variants are
// filled after the Type is interned, so recursive types work.
type Named struct {
	Name     string // unique and printable: "main.User", "Option[int]"
	Pkg      string
	Origin   any // the checker's generic declaration
	Args     []*Type
	Fields   []Field   // Struct
	Variants []Variant // Enum
	// DropFn is the symbol of the type's drop method ("" if none). It takes &mut T.
	DropFn string
	// Iface marks an interface value: a Struct of the two rawptr fields data
	// and vtable. It owns what data points to (DropFn is "$iface").
	Iface bool
	// View: a field or payload can hold a borrow, so the value counts as one.
	View bool
}

type Field struct {
	Name     string
	Type     *Type
	Embedded bool // its fields and methods count as the struct's own
}

type Variant struct {
	Name  string
	Types []*Type
}

// Universe interns types.
type Universe struct {
	byKey map[string]*Type
	next  int
}

func NewUniverse() *Universe { return &Universe{byKey: map[string]*Type{}} }

func (u *Universe) intern(key string, mk func() *Type) *Type {
	if t, ok := u.byKey[key]; ok {
		return t
	}
	t := mk()
	u.next++
	t.id = u.next
	u.byKey[key] = t
	return t
}

var kindNames = map[Kind]string{Void: "void", Never: "never", Bool: "bool", Int8: "int8",
	Int16: "int16", Int32: "int32", Int64: "int", Uint8: "byte", Uint16: "uint16", Uint32: "uint32",
	Uint64: "uint", Float32: "float32", Float64: "float64", String: "string"}

// Basic returns the type of a kind without parts.
func (u *Universe) Basic(k Kind) *Type {
	n, ok := kindNames[k]
	if !ok {
		panic(fmt.Sprintf("types: kind %d is not basic", k))
	}
	return u.intern(n, func() *Type { return &Type{Kind: k, str: n} })
}

func (u *Universe) wrap(k Kind, e *Type, mut bool, n int64, str string) *Type {
	key := fmt.Sprintf("%d/%v/%d/%d", k, mut, n, e.id)
	return u.intern(key, func() *Type { return &Type{Kind: k, Elem: e, Mut: mut, Len: n, str: str} })
}

func (u *Universe) List(e *Type) *Type { return u.wrap(List, e, false, 0, "[]"+e.str) }
func (u *Universe) Array(n int64, e *Type) *Type {
	return u.wrap(Array, e, false, n, fmt.Sprintf("[%d]%s", n, e.str))
}
func (u *Universe) Box(e *Type) *Type    { return u.wrap(Box, e, false, 0, "*"+e.str) }
func (u *Universe) Ref(e *Type) *Type    { return u.wrap(Ref, e, false, 0, "&"+e.str) }
func (u *Universe) RefMut(e *Type) *Type { return u.wrap(Ref, e, true, 0, "&mut "+e.str) }
func (u *Universe) RawPtr(e *Type) *Type { return u.wrap(RawPtr, e, false, 0, "rawptr["+e.str+"]") }

func join(ts []*Type) (key, str string) {
	var k, s []string
	for _, t := range ts {
		k = append(k, fmt.Sprint(t.id))
		s = append(s, t.str)
	}
	return strings.Join(k, ","), strings.Join(s, ", ")
}

func (u *Universe) Tuple(ts ...*Type) *Type {
	if len(ts) == 0 {
		return u.Basic(Void)
	}
	k, s := join(ts)
	return u.intern("t/"+k, func() *Type { return &Type{Kind: Tuple, Elems: ts, str: "(" + s + ")"} })
}

func (u *Universe) Func(params []*Type, res *Type) *Type {
	k, s := join(params)
	return u.intern(fmt.Sprintf("f/%s/%d", k, res.id), func() *Type {
		str := "func(" + s + ")"
		if res.Kind != Void {
			str += " " + res.str
		}
		return &Type{Kind: Func, Elems: params, Result: res, str: str}
	})
}

// NamedType returns the Struct or Enum type with this unique name. fresh is
// true the first time: the caller must then fill in Fields or Variants.
func (u *Universe) NamedType(k Kind, name string) (t *Type, fresh bool) {
	key := "n/" + name
	if t, ok := u.byKey[key]; ok {
		return t, false
	}
	return u.intern(key, func() *Type { return &Type{Kind: k, str: name, Named: &Named{Name: name}} }), true
}

func (t *Type) String() string { return t.str }

// ID is stable within one compilation and unique per type.
func (t *Type) ID() int { return t.id }

func (t *Type) IsInt() bool    { return t.Kind >= Int8 && t.Kind <= Uint64 }
func (t *Type) IsSigned() bool { return t.Kind >= Int8 && t.Kind <= Int64 }
func (t *Type) IsFloat() bool  { return t.Kind == Float32 || t.Kind == Float64 }
func (t *Type) IsNumber() bool { return t.IsInt() || t.IsFloat() }

// Bits is the width of a number type.
func (t *Type) Bits() int {
	switch t.Kind {
	case Int8, Uint8:
		return 8
	case Int16, Uint16:
		return 16
	case Int32, Uint32, Float32:
		return 32
	case Int64, Uint64, Float64:
		return 64
	}
	panic("types: Bits of " + t.str)
}

// IsCopy reports whether using a value copies it instead of moving it.
// Exclusive borrows move (the checker reborrows them where needed).
func (t *Type) IsCopy() bool {
	switch t.Kind {
	case String, List, Box, Func:
		return false
	case Ref:
		return !t.Mut
	case Array:
		return t.Elem.IsCopy()
	}
	return !t.Exclusive() && all(t, (*Type).IsCopy)
}

// Exclusive reports a std type that stands for an exclusive borrow without
// having one as a field: __Chunks[T, &mut T]. A second copy would lend the same
// elements twice.
func (t *Type) Exclusive() bool {
	if t.Kind != Struct {
		return false
	}
	for _, a := range t.Named.Args {
		if a.Kind == Ref && a.Mut {
			return true
		}
	}
	return false
}

// NeedsDrop reports whether dropping a value does anything.
func (t *Type) NeedsDrop() bool {
	switch t.Kind {
	case String, List, Box, Func:
		return true
	case Ref, RawPtr:
		return false
	case Array:
		return t.Len > 0 && t.Elem.NeedsDrop()
	}
	return any_(t, (*Type).NeedsDrop)
}

// HoldsBorrow reports whether a value of this type can carry a borrow the
// borrow checker has to follow. A func value may have captured one.
func (t *Type) HoldsBorrow() bool {
	switch t.Kind {
	case Ref, Func:
		return true
	case Array, List, Box:
		return t.Elem.HoldsBorrow()
	case Tuple:
		for _, e := range t.Elems {
			if e.HoldsBorrow() {
				return true
			}
		}
	case Struct, Enum:
		if t.Named.View {
			return true
		}
		// Generic arguments of library types: Option[&T], Task[&T].
		for _, a := range t.Named.Args {
			if a.HoldsBorrow() {
				return true
			}
		}
	}
	return false
}

func parts(t *Type) []*Type {
	var ps []*Type
	switch t.Kind {
	case Struct:
		for _, f := range t.Named.Fields {
			ps = append(ps, f.Type)
		}
	case Enum:
		for _, v := range t.Named.Variants {
			ps = append(ps, v.Types...)
		}
	case Tuple:
		ps = t.Elems
	}
	return ps
}

func all(t *Type, f func(*Type) bool) bool {
	if t.Named != nil && t.Named.DropFn != "" {
		return false
	}
	for _, p := range parts(t) {
		if !f(p) {
			return false
		}
	}
	return true
}

func any_(t *Type, f func(*Type) bool) bool {
	if t.Named != nil && t.Named.DropFn != "" {
		return true
	}
	for _, p := range parts(t) {
		if f(p) {
			return true
		}
	}
	return false
}
