// Package mir is Alloy's own intermediate representation: a control-flow graph
// over typed places in which every move, borrow, drop and check is explicit.
//
// Locals are mutable slots, not SSA values. LLVM's SROA turns them into
// registers; what LLVM can't recover, who owns what, is what this IR is for.
package mir

import (
	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/types"
)

// VTable is hir.VTable with the thunks by symbol.
type VTable struct {
	Iface    *types.Type
	Concrete *types.Type
	ID       int64
	Methods  []string
}

type Program struct {
	Tables  []*hir.Table
	VTables []*VTable
	U       *types.Universe
	Funcs   []*Func
	BySym   map[string]*Func
	Main    *Func
	// OverflowPanic: signed +,-,*,negation panic instead of wrapping; set by driver frontend from Options.
	OverflowPanic bool
}

type Func struct {
	Sym    string
	Pos    ast.Pos
	Extern bool
	Inline bool
	Cold   bool
	// Locals[0] is the result (type Void if none). Locals[1:1+NParams] are the
	// parameters. The rest are variables and temporaries.
	Locals  []*Local
	NParams int
	// IsClosure: the last parameter is the environment, a RawPtr to the Tuple of
	// captures. Every func value is called with (params..., env), so FuncRef to a
	// plain function goes through a shim that ignores env.
	IsClosure bool
	Blocks    []*Block // Blocks[0] is the entry
	Facts     Facts
	// Lends is what a call hands on: from hir for the library, found by own for
	// the rest. nil: anything may happen.
	Lends  *hir.Lends
	Clones bool // as in hir
}

// Facts are what the passes proved, for codegen.
type Facts struct {
	NoAlloc bool // never allocates
	// ReadsOnlyArgs, NoSync ... may be added by opt; codegen treats absent as false.
}

type Local struct {
	Name string // "" for temporaries
	Type *types.Type
	Pos  ast.Pos
}

type LocalID int

// Place is a local followed by projections.
type Place struct {
	Local LocalID
	Proj  []Proj
}

type ProjKind int

const (
	ProjField   ProjKind = iota // struct or tuple field N
	ProjVariant                 // payload N of enum variant V; only after a Discr test
	ProjIndex                   // element Idx of a List, Array or String; never checked here
	ProjDeref                   // through a Ref, Box or RawPtr
)

type Proj struct {
	Kind ProjKind
	N    int
	V    int
	Idx  Operand     // ProjIndex
	Type *types.Type // the type after this projection
}

type OperandKind int

const (
	OpCopy OperandKind = iota // read a place of a copy type
	OpMove                    // read a place and leave it uninitialised
	OpConst
)

type Operand struct {
	Kind  OperandKind
	Place Place
	Type  *types.Type
	Const any // bool, int64, uint64, float64, string (&string or string), nil = zero value of Type
}

// ---- right-hand sides ----

type Rvalue interface{}

type (
	Use   struct{ X Operand }
	Unary struct {
		Op string
		X  Operand
	}
	Binary struct {
		Op   string
		X, Y Operand
	} // as hir.Binary; X.Type decides signedness
	Cast struct {
		X  Operand
		To *types.Type
	}
	// Ref borrows a place. A shared Ref of a String or List place is the pair
	// {ptr, len}; every other Ref is a pointer.
	Ref struct {
		Place Place
		Mut   bool
	}
	// Window is {ptr+lo, hi-lo} of a List, Array or String place, after the bounds
	// checks lower emitted.
	Window struct {
		Place  Place
		Lo, Hi Operand
		Mut    bool
	}
	// Aggregate builds a Struct, Tuple or Array, or variant V of an Enum.
	Aggregate struct {
		Type  *types.Type
		V     int
		Elems []Operand
	}
	Discr struct{ Place Place } // variant number of an enum place, as int
	Len   struct{ Place Place } // of a List, String or Array place, as int
	// FuncVal is a func value. Env is a RawPtr operand or a null constant; EnvDrop
	// is the symbol of func(env) that frees a heap environment, or "".
	FuncVal struct {
		Type    *types.Type
		Sym     string
		Env     Operand
		EnvDrop string
	}
	Intrinsic struct {
		Op    hir.Op
		TArgs []*types.Type
		Args  []Operand
		Type  *types.Type
	}
)

// ---- statements ----

type Stmt interface{}

type (
	// Assign initialises Dst. It never drops the old value: lower emits a Drop
	// before it where one may be needed.
	Assign struct {
		Dst Place
		X   Rvalue
		Pos ast.Pos
	}
	// Call: Sym is a function, or "" with Ptr a Ref(Func) operand. Dst.Local is 0
	// with a Void type when the result is unused or absent.
	Call struct {
		Dst      Place
		Sym      string
		Ptr      *Operand
		Args     []Operand
		Pos      ast.Pos
		Detached bool // see hir.Func
	}
	// Drop ends the value in Place. lower emits it on every path where the place
	// may be initialised; own removes it where the value has been moved and adds
	// a flag test where that depends on the path.
	Drop struct {
		Place Place
		Pos   ast.Pos
	}
	// Forget marks a local as uninitialised without dropping it.
	Forget struct{ Local LocalID }
	// StorageDead ends a local's life. A borrow of it that is still used later is
	// an error.
	StorageDead struct {
		Local LocalID
		Pos   ast.Pos
	}
	// BoundsCheck panics unless 0 <= Idx < Len (Kind Index) or 0 <= Idx <= Len
	// (Kind Slice). opt deletes the ones it can prove.
	BoundsCheck struct {
		Idx, Len Operand
		Slice    bool
		Pos      ast.Pos
	}
	// NonZero panics with "integer divide by zero" if X is zero.
	NonZero struct {
		X   Operand
		Pos ast.Pos
	}
	// Hold makes the borrows inside Args count as held by Holder. Used for the
	// arguments of a task and its scope. No code.
	Hold struct {
		Holder LocalID
		Args   []Operand
		Pos    ast.Pos
	}
	// Keep counts as a use of Local, so that what it holds stays borrowed until
	// here. No code.
	Keep struct{ Local LocalID }
)

// ---- terminators ----

type Term interface{}

type (
	Goto struct{ To *Block }
	If   struct {
		Cond       Operand
		Then, Else *Block
		Likely     int
	} // Likely: 0 unknown, 1 then, 2 else
	Switch struct {
		X       Operand
		Vals    []int64
		To      []*Block
		Default *Block
	} // Default nil: unreachable
	Return struct{}
	Panic  struct {
		Msg Operand
		Pos ast.Pos
	} // Msg is a &string
	Unreachable struct{}
)

type Block struct {
	ID    int
	Stmts []Stmt
	Term  Term
	// Loop marks a loop header, for opt.
	Loop bool
	// Slow marks the header of a loop that opt made a faster copy of.
	Slow bool
}

// ---- helpers ----

func (f *Func) NewLocal(name string, t *types.Type, pos ast.Pos) LocalID {
	f.Locals = append(f.Locals, &Local{Name: name, Type: t, Pos: pos})
	return LocalID(len(f.Locals) - 1)
}

func (f *Func) NewBlock() *Block {
	b := &Block{ID: len(f.Blocks)}
	f.Blocks = append(f.Blocks, b)
	return b
}

// PlaceType is the type of the storage p names.
func (f *Func) PlaceType(p Place) *types.Type {
	if n := len(p.Proj); n > 0 {
		return p.Proj[n-1].Type
	}
	return f.Locals[p.Local].Type
}

func L(id LocalID) Place { return Place{Local: id} }

// With returns p extended by one projection. It never shares the slice.
func (p Place) With(j Proj) Place {
	q := make([]Proj, len(p.Proj), len(p.Proj)+1)
	copy(q, p.Proj)
	return Place{Local: p.Local, Proj: append(q, j)}
}

// Succs lists the blocks a terminator can jump to.
func Succs(t Term) []*Block {
	switch t := t.(type) {
	case *Goto:
		return []*Block{t.To}
	case *If:
		return []*Block{t.Then, t.Else}
	case *Switch:
		s := append([]*Block(nil), t.To...)
		if t.Default != nil {
			s = append(s, t.Default)
		}
		return s
	}
	return nil
}
