// Package typedreset derives, from a Go type, how the storage of a value of
// that type is returned to its zero state so it can be reused, which parts
// hold references the garbage collector must stop seeing, and which types
// are declined (issue #78).
//
// Reuse generated from this package is ordinary typed Go source: a typed
// variable assigned its zero or literal value. It never reinterprets memory,
// bypasses write barriers or hides pointers in untyped storage, so the
// runtime's type metadata and pointer bitmaps stay those the compiler
// derives. What this package decides is only what the assignment has to
// cover.
package typedreset

import (
	"go/types"
	"sort"
	"strings"
)

// Reset actions, one per node.
const (
	ActAssignZero       = "assign_zero"        // scalar: x = 0
	ActEmptyString      = "empty_string"       // string: x = ""
	ActClearReference   = "clear_reference"    // pointer, func: x = nil
	ActClearInterface   = "clear_interface"    // interface: dynamic type and value dropped
	ActDropSlice        = "drop_slice"         // slice header: x = nil; backing array is released to the collector
	ActDropMap          = "drop_map"           // map: x = nil; the map is released to the collector
	ActZeroArray        = "zero_array"         // array: typed zeroing of every element
	ActWholeValue       = "whole_value"        // struct: x = T{} (or the original literal)
	ActRejected         = "rejected"           // the type is declined
	ActRecursiveCut     = "recursive_cut"      // a type already on the path: cleared by the enclosing reference
	ActClearThenReslice = "clear_then_reslice" // slice kept for reuse: clear(x[:n]); x = x[:0]
)

// Decline codes for rejected types.
const (
	DeclineChannel   = "channel"
	DeclineSync      = "synchronization_primitive"
	DeclineUnsafe    = "unsafe_pointer"
	DeclineFinalizer = "finalizer_or_weak_reference"
	DeclineTypeParam = "type_parameter"
	DeclineNoCopy    = "no_copy"
	DeclineTooLarge  = "too_many_positions"
)

// maxPositions bounds the reset tree of one type. Types that hold slices or maps
// of each other have a position for every path through them, and the number of
// paths grows with the factorial of the number of types. A type with more
// positions is declined.
const maxPositions = 1 << 16

// Node is one position in a type's reset tree.
type Node struct {
	Path string `json:"path"`
	Type string `json:"type"`
	Kind string `json:"kind"`
	// Action is what resetting the position requires.
	Action string `json:"action"`
	// Pointers is true when the position holds references the garbage
	// collector follows, so leaving it unreset retains what it points at.
	Pointers bool `json:"pointers"`
	// Why is set on rejected and cut nodes.
	Why      string  `json:"why,omitempty"`
	Code     string  `json:"decline_code,omitempty"`
	Children []*Node `json:"children,omitempty"`
}

// Reset is the reset plan for one type.
type Reset struct {
	Type string `json:"type"`
	// PointerContaining reports whether any position holds references.
	PointerContaining bool  `json:"pointer_containing"`
	Root              *Node `json:"root"`
	// Declines lists why the type is not supported, empty when it is.
	Declines []Decline `json:"declines,omitempty"`
	// Obligations are what a transformation must do for this type beyond
	// the lifetime proof.
	Obligations []string `json:"obligations"`

	positions int
}

// Decline is one unsupported position.
type Decline struct {
	Path   string `json:"path"`
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

// Supported reports whether the type may be reused.
func (r *Reset) Supported() bool { return len(r.Declines) == 0 }

// Options carries program-wide facts the type alone does not show.
type Options struct {
	// Finalized holds types a finalizer, cleanup or weak pointer is
	// attached to anywhere in the program.
	Finalized map[string]bool
}

// For builds the reset plan of t.
func For(t types.Type, opts Options) *Reset {
	r := &Reset{Type: t.String()}
	onPath := map[types.Type]bool{}
	r.Root = walk("", t, onPath, opts, r)
	r.PointerContaining = r.Root.Pointers
	sort.SliceStable(r.Declines, func(i, j int) bool { return r.Declines[i].Path < r.Declines[j].Path })
	r.Obligations = obligations(r)
	return r
}

func obligations(r *Reset) []string {
	if !r.Supported() {
		return nil
	}
	o := []string{"zero_value_equivalence", "no_surviving_alias_to_previous_instance"}
	if r.PointerContaining {
		o = append(o, "clear_obsolete_references", "no_hidden_references_in_unused_capacity", "preserve_nil_versus_empty")
	}
	return o
}

// walk adds t at path. Only a named type can lead back to itself, through an
// element or a key as well as through a field, so every named type on the path is
// cut. Reaching one again adds nothing: the enclosing slice or map is dropped as
// a whole, and what the type declines was found where it was first entered.
func walk(path string, t types.Type, onPath map[types.Type]bool, opts Options, r *Reset) *Node {
	n := &Node{Path: path, Type: t.String()}
	t = types.Unalias(t)
	if onPath[t] {
		n.Kind, n.Action = shapeOf(t), ActRecursiveCut
		return n
	}
	if r.positions++; r.positions > maxPositions {
		n.Kind, n.Action, n.Code, n.Why = kindOf(t), ActRejected, DeclineTooLarge, "the type has too many positions to list"
		if r.positions == maxPositions+1 {
			r.Declines = append(r.Declines, Decline{Path: path, Code: DeclineTooLarge, Detail: n.Why})
		}
		return n
	}
	if _, ok := t.(*types.Named); ok {
		onPath[t] = true
		defer delete(onPath, t)
	}
	if code, why := declined(t, opts); code != "" {
		n.Kind, n.Action, n.Code, n.Why = kindOf(t), ActRejected, code, why
		r.Declines = append(r.Declines, Decline{Path: path, Code: code, Detail: why})
		return n
	}
	switch u := t.Underlying().(type) {
	case *types.Basic:
		switch {
		case u.Info()&types.IsString != 0:
			n.Kind, n.Action, n.Pointers = "string", ActEmptyString, true
		case u.Kind() == types.UnsafePointer:
			n.Kind, n.Action, n.Code, n.Why = "unsafe_pointer", ActRejected, DeclineUnsafe, "unsafe.Pointer: arbitrary reinterpretation is not modelled"
			r.Declines = append(r.Declines, Decline{Path: path, Code: DeclineUnsafe, Detail: n.Why})
		default:
			n.Kind, n.Action = "scalar", ActAssignZero
		}
	case *types.Pointer:
		n.Kind, n.Action, n.Pointers = "pointer", ActClearReference, true
		// The pointer is cleared, the pointee is not touched: its storage
		// is not ours to reset. Its type is therefore not walked.
	case *types.Signature:
		n.Kind, n.Action, n.Pointers = "func", ActClearReference, true
	case *types.Interface:
		n.Kind, n.Action, n.Pointers = "interface", ActClearInterface, true
	case *types.Slice:
		n.Kind, n.Action, n.Pointers = "slice", ActDropSlice, true
		n.Children = append(n.Children, walk(join(path, "[]"), u.Elem(), onPath, opts, r))
	case *types.Map:
		n.Kind, n.Action, n.Pointers = "map", ActDropMap, true
		n.Children = append(n.Children, walk(join(path, "[key]"), u.Key(), onPath, opts, r), walk(join(path, "[value]"), u.Elem(), onPath, opts, r))
	case *types.Array:
		n.Kind, n.Action = "array", ActZeroArray
		c := walk(join(path, "[]"), u.Elem(), onPath, opts, r)
		n.Children = append(n.Children, c)
		n.Pointers = c.Pointers
	case *types.Struct:
		n.Kind, n.Action = "struct", ActWholeValue
		for i := 0; i < u.NumFields(); i++ {
			f := u.Field(i)
			c := walk(join(path, f.Name()), f.Type(), onPath, opts, r)
			n.Children = append(n.Children, c)
			n.Pointers = n.Pointers || c.Pointers
		}
	case *types.Chan:
		n.Kind, n.Action, n.Code, n.Why = "chan", ActRejected, DeclineChannel, "channels are rejected conservatively"
		r.Declines = append(r.Declines, Decline{Path: path, Code: DeclineChannel, Detail: n.Why})
	case *types.TypeParam:
		n.Kind, n.Action, n.Code, n.Why = "type_parameter", ActRejected, DeclineTypeParam, "the type depends on a type parameter"
		r.Declines = append(r.Declines, Decline{Path: path, Code: DeclineTypeParam, Detail: n.Why})
	default:
		n.Kind, n.Action = "other", ActAssignZero
	}
	return n
}

func join(path, elem string) string {
	if path == "" {
		return elem
	}
	if strings.HasPrefix(elem, "[") {
		return path + elem
	}
	return path + "." + elem
}

// shapeOf is the kind of a type that can lead back to itself.
func shapeOf(t types.Type) string {
	switch t.Underlying().(type) {
	case *types.Slice:
		return "slice"
	case *types.Map:
		return "map"
	case *types.Array:
		return "array"
	}
	return "struct"
}

func kindOf(t types.Type) string {
	switch t.Underlying().(type) {
	case *types.Struct:
		return "struct"
	case *types.Chan:
		return "chan"
	}
	return "named"
}

// declined reports whether the named type itself is unsupported.
func declined(t types.Type, opts Options) (code, why string) {
	if opts.Finalized[t.String()] {
		return DeclineFinalizer, "a finalizer, cleanup or weak pointer is attached to this type in the program"
	}
	named, ok := t.(*types.Named)
	if !ok {
		return "", ""
	}
	if obj := named.Obj(); obj.Pkg() != nil {
		switch obj.Pkg().Path() {
		case "sync", "sync/atomic":
			return DeclineSync, "synchronization primitive " + obj.Pkg().Path() + "." + obj.Name() + ": reuse would change its state or break its no-copy rule"
		case "runtime", "weak", "unique":
			return DeclineFinalizer, "runtime-managed type " + obj.Pkg().Path() + "." + obj.Name()
		}
	}
	// A type with a pointer-receiver Lock method is a no-copy lock by
	// convention (sync.Locker); assigning over it is the copy vet forbids.
	ms := types.NewMethodSet(types.NewPointer(named))
	if ms.Lookup(nil, "Lock") != nil && ms.Lookup(nil, "Unlock") != nil {
		return DeclineNoCopy, "type has Lock and Unlock methods: a lock must not be reset by assignment"
	}
	return "", ""
}

// DecoderMethods are the methods by which a type decodes itself.
var DecoderMethods = []string{"UnmarshalJSON", "UnmarshalJSONFrom", "UnmarshalText", "UnmarshalXML", "UnmarshalXMLAttr", "GobDecode", "UnmarshalBinary"}

// CustomDecoder returns the path of the first position at or below t whose
// type has its own decoding methods (UnmarshalJSON, UnmarshalText,
// UnmarshalXML, GobDecode, UnmarshalBinary), or "" and false. Such a method
// is handed a pointer to the position's storage and may keep it.
func CustomDecoder(t types.Type) (string, bool) {
	seen := map[types.Type]bool{}
	var walk func(path string, t types.Type) (string, bool)
	walk = func(path string, t types.Type) (string, bool) {
		if seen[t] {
			return "", false
		}
		seen[t] = true
		for _, name := range DecoderMethods {
			obj, _, _ := types.LookupFieldOrMethod(types.NewPointer(t), true, nil, name)
			if _, ok := obj.(*types.Func); ok {
				if path == "" {
					return "(root)", true
				}
				return path, true
			}
		}
		switch u := t.Underlying().(type) {
		case *types.Struct:
			for i := 0; i < u.NumFields(); i++ {
				if p, ok := walk(join(path, u.Field(i).Name()), u.Field(i).Type()); ok {
					return p, true
				}
			}
		case *types.Slice:
			return walk(join(path, "[]"), u.Elem())
		case *types.Array:
			return walk(join(path, "[]"), u.Elem())
		case *types.Map:
			if p, ok := walk(join(path, "[key]"), u.Key()); ok {
				return p, true
			}
			return walk(join(path, "[value]"), u.Elem())
		case *types.Pointer:
			return walk(join(path, "*"), u.Elem())
		}
		return "", false
	}
	return walk("", t)
}
