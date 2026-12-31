// Package hir is the typed, monomorphic, desugared tree the checker produces
// and package lower turns into MIR.
//
// What is already done here: names, types, generics, method lookup, parameter
// modes, auto-deref, operator and range desugaring, `?`, fmt expansion, and the
// choice between copying, moving and borrowing at every use of a place.
//
// What is not done: whether moves and borrows are legal (package own).
package hir

import (
	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/types"
)

// Table is a constant array, list, struct or tuple. Value is as in Const, with a
// []any for each array, list, struct and tuple, a TableTag for an enum without data,
// and nil for the zero value.
type Table struct {
	Type  *types.Type
	Value any
}

type TableTag int

// VTable is the method table of one concrete type used as one interface.
type VTable struct {
	Iface    *types.Type
	Concrete *types.Type
	ID       int64 // one per concrete type, also for types that differ only in name
	// Methods are thunks, in the interface's order: (args..., self) with self a
	// borrow of the concrete value.
	Methods []*Func
}

type Program struct {
	Tables  []*Table // constant arrays, read by StaticRef
	VTables []*VTable
	U       *types.Universe
	Funcs   []*Func // every instantiation that is reachable, prelude included
	Main    *Func
}

type Func struct {
	Sym    string // unique link name, e.g. "main.User.Name", "Max[int]"
	Pos    ast.Pos
	Extern bool     // C function: Body is nil, Sym is the C name
	Params []*Local // types are lowered: Ref for a borrowed parameter
	Result *types.Type
	Body   *Block
	// Captures are the variables of an enclosing function a closure uses. Inside
	// Body they are ordinary locals: type Ref(T) or RefMut(T) when captured by
	// borrow, T when captured by copy or move.
	Captures []*Local
	// Guarded: an own func that changes its captures. Its environment ends with
	// a word that is set while it runs, and a call that finds it set panics: the
	// func value may be reachable twice, and nothing in its type says so.
	Guarded bool
	// Detached: the result carries what the first argument's referent borrows,
	// but doesn't borrow the referent itself (next of chunks_mut).
	Detached bool
	// Lends is set for library functions, whose bodies work through raw pointers.
	// The checks work it out for the others.
	Lends  *Lends
	Clones bool // a clone method: the library takes its result for a value of its own
	HasGo  bool // contains a task scope of its own (SPEC 8)
	Inline bool // small prelude function: always inline
	Cold   bool
}

// Lends says what a call hands on of its arguments (SPEC 5.7). Parameters count
// from 0, receiver first.
type Lends struct {
	Result []Part   // what of each parameter the result may borrow
	Store  [][]Part // Store[i][j]: what of j may be stored in what i refers to
	// Written: taken from the signature, not found in the body.
	Written bool
	// Where has the place in the body that hands back each parameter itself.
	Where []ast.Pos
}

// Part is a set of the two things that a borrow of an argument can be.
type Part uint8

const (
	Itself Part = 1 << iota // the argument, such as p in p.buf
	Inside                  // what the argument borrows, such as p.src
)

// NewLends returns Lends for n parameters that hands on nothing.
func NewLends(n int) *Lends {
	l := &Lends{Result: make([]Part, n), Store: make([][]Part, n), Where: make([]ast.Pos, n)}
	for i := range l.Store {
		l.Store[i] = make([]Part, n)
	}
	return l
}

type Local struct {
	Name string
	Type *types.Type
	Pos  ast.Pos
	// ClosurePoints: a func literal or local function points this reference or
	// box elsewhere, at a time that isn't known.
	ClosurePoints bool
}

// ---- expressions ----

type Expr interface{ Type() *types.Type }

// T carries type and position. Every expression embeds it.
type T struct {
	Ty  *types.Type
	Pos ast.Pos
}

func (t T) Type() *types.Type { return t.Ty }
func (t T) Position() ast.Pos { return t.Pos }

// Place expressions name storage. They appear only inside Copy, Move, Borrow,
// Assign and other place expressions, never directly as a value.
type (
	Var struct {
		T
		Local *Local
	}
	// Field of a struct or tuple. X is a place.
	Field struct {
		T
		X     Expr
		Index int
	}
	// Index of a List or Array place, or of a String place (yields a byte).
	// Unchecked when the checker knows the index is in range.
	Index struct {
		T
		X         Expr
		I         Expr
		Unchecked bool
	}
	// Deref of a Ref, Box or RawPtr. X is a place, or any value expression of a
	// Ref or RawPtr type (a call result, for example).
	Deref struct {
		T
		X Expr
	}
	// Temp is the storage of a value that has no name. It lives until the end of
	// the enclosing statement and is dropped then.
	Temp struct {
		T
		X Expr
	}
)

// Value expressions.
type (
	// Const: V is bool, int64, uint64, float64 or string, by type.
	Const struct {
		T
		V any
		// Folded: the value of a call or an index that the checker worked
		// out. It isn't a constant of the language, so it isn't const data.
		Folded bool
	}
	Copy struct {
		T
		Place Expr
	}
	Move struct {
		T
		Place Expr
	} // Place is a Var
	Borrow struct {
		T
		Place Expr
		Mut   bool
	}
	// Window is xs[lo:hi] of a List, Array or String place: Ref(List) or Ref(String).
	// Lo and Hi may be nil.
	Window struct {
		T
		Place  Expr
		Lo, Hi Expr
		Mut    bool
	}

	// Call: exactly one of Fn, Ptr is set. Ptr is a value of Ref(Func) type.
	Call struct {
		T
		Fn   *Func
		Ptr  Expr
		Args []Expr
	}
	// Op: "-" "!" "^" unary; "+ - * / % & | ^ &^ << >> == != < <= > >=" on numbers,
	// bool and rawptr. Comparisons and + on other types are calls by now.
	Unary struct {
		T
		Op string
		X  Expr
	}
	Binary struct {
		T
		Op   string
		X, Y Expr
	}
	Logic struct {
		T
		And  bool
		X, Y Expr
	} // && ||, short circuit
	Conv struct {
		T
		X Expr
	} // number to number, rawptr casts
	If struct {
		T
		Cond       Expr
		Then, Else Expr
	} // Else nil only if void

	StructLit struct {
		T
		Fields []Expr
	} // Struct or Tuple; all fields present
	EnumLit struct {
		T
		Variant int
		Args    []Expr
	}
	ArrayLit struct {
		T
		Elems []Expr
	}
	ListLit struct {
		T
		Elems []Expr
	} // allocates
	Repeat struct {
		T
		X Expr
	} // zero value of an array type etc: X nil = all zero bytes
	BoxNew struct {
		T
		X Expr
	}
	FuncRef struct {
		T
		Fn *Func
	} // a function value without environment
	// Closure: Captured has one value per Fn.Captures (a Borrow, Copy or Move).
	// Heap reports an `own func`; otherwise the environment is on the stack.
	Closure struct {
		T
		Fn       *Func
		Captured []Expr
		Heap     bool
	}

	// Match on a place or value. With ByMove, X is a value whose parts the
	// patterns take; what they don't take is dropped. Otherwise X is a place and
	// bindings are Borrow or Copy of its parts.
	Match struct {
		T
		X          Expr
		ByMove     bool
		Arms       []*Arm
		Exhaustive bool
	}

	// BlockExpr runs Stmts and yields Value (nil if void or never).
	BlockExpr struct {
		T
		Block *Block
		Value Expr
	}

	// Intrinsic: see the Op constants.
	Intrinsic struct {
		T
		Op    Op
		TArgs []*types.Type
		Args  []Expr
	}

	// Go starts Fn(Args) or a closure Ptr() in the innermost scope. Type is the
	// prelude Task[R].
	Go struct {
		T
		Fn   *Func
		Ptr  Expr
		Args []Expr
	}
)

type Arm struct {
	Pat   Pat
	Guard Expr // may be nil; bindings are borrows while it runs
	Body  Expr
	Cold  bool // rarely taken: the error arm of `?`
}

type Pat interface{}

type (
	WildPat struct{}
	BindPat struct {
		Local *Local
		// How the binding gets its value from the matched part.
		Mode BindMode
	}
	ConstPat struct {
		Value *Const
		Eq    *Func
	} // Eq set for strings: func(&string, &string) bool
	VariantPat struct {
		Type    *types.Type
		Variant int
		Args    []Pat
	}
	TuplePat struct{ Args []Pat } // of a tuple or struct, all parts present
	OrPat    struct{ Alts []Pat } // no bindings inside
	DerefPat struct{ X Pat }      // the part is a Ref or Box; match what it points to
)

type BindMode int

const (
	BindCopy BindMode = iota
	BindRef
	BindRefMut
	BindMove
)

// Op names a built-in operation. Args follow in order. "n" is an int count of
// elements, never bytes.
type Op int

const (
	OpInvalid     Op = iota
	PtrLoad          // (p RawPtr[T]) T
	PtrStore         // (p, v)
	PtrAdd           // (p, n) RawPtr
	PtrSub           // (p, q) int: elements between
	PtrOfPlace       // (Borrow or BorrowMut of the place) RawPtr
	SizeOf           // TArgs[0]
	AlignOf          // TArgs[0]
	NeedsDrop        // TArgs[0] bool
	DropAt           // (p RawPtr[T]) runs drop glue
	DropFn           // TArgs[0]; RawPtr[byte] to func(*T), null if nothing to drop
	Forget           // (v) no drop
	MemAlloc         // TArgs[0] (n) RawPtr[T]
	MemAllocZero     // TArgs[0] (n) RawPtr[T], zeroed
	MemFree          // (p, n)
	MemRealloc       // (p, old, new) RawPtr
	MemCopy          // (dst, src, n) no overlap
	MemMove          // (dst, src, n)
	MemZero          // (p, n)
	ListPtr          // (Borrow list) RawPtr[T]
	ListCap          // (Borrow list) int
	ListFromRaw      // (p, len, cap) []T
	ListSet          // (BorrowMut list, p, len, cap) without dropping
	WindowRaw        // (p, len) Ref(List)
	StrPtr           // (Borrow string) RawPtr[byte]
	StrCap           // (Borrow string) int
	StrFromRaw       // (p, len, cap) string
	StrWindow        // (p, len) Ref(String)
	StrSet           // (BorrowMut string, p, len, cap) without dropping
	Len              // (Borrow of List, String or Array) int
	Likely           // (b) b
	Unlikely         // (b) b
	Panic            // (Ref string) never
	RefFromPtr       // (p RawPtr[T]) Ref(T)
	RefMutFromPtr    // (p RawPtr[T]) RefMut(T)
	Sqrt             // float64 and other maths LLVM knows: one operand
	Floor
	Ceil
	Trunc
	Fabs
	Fma      // (a, b, c)
	Popcount // integers
	Clz
	Ctz
	Bswap
	RotL         // (x, k)
	MulHi        // (a, b uint64) uint64: high half
	AtomicLoad   // (p RawPtr[int]) int, sequentially consistent
	AtomicStore  // (p, v)
	AtomicAdd    // (p, v) old
	AtomicCAS    // (p, old, new) bool
	ScopeCurrent // () RawPtr[byte]: the innermost scope's handle
	FnPtr        // (FuncRef) RawPtr[byte]: C function pointer of a non-closure
	StaticRef    // (table int) Ref(T): the data of Program.Tables[table]
	IfaceMake    // (v own C, vtable int) Iface: moves v to the heap
	IfaceRef     // (Borrow C, vtable int) Ref(Iface): no allocation
	IfaceMethod  // (Borrow Iface, k int) Ref(Func): method k bound to the value
	IfaceTypeID  // (Borrow Iface) int: VTable.ID of the value inside
	VTablePtr    // (vtable int) RawPtr[byte]
	IfaceRecast  // (Borrow or BorrowMut Iface, vtable RawPtr[byte]) Ref or RefMut of another Iface: no allocation
)

// ---- statements ----

type Stmt interface{}

type Block struct{ Stmts []Stmt }

type (
	Let struct {
		Local *Local
		Init  Expr
		Pos   ast.Pos
		// Extend: Temps inside Init live as long as Local does (to the end of the
		// enclosing block), because Local may borrow from them.
		Extend bool
		// ForDefer: the next Defer in this block reads Local when its call
		// runs, so Local is dropped after that and not at the end of the block.
		ForDefer bool
	} // Init nil: declared, not yet set
	// LetTuple evaluates Init, a Tuple or Struct value, and moves its parts into Locals.
	// A nil local means that part is dropped at once.
	LetTuple struct {
		Locals []*Local
		Init   Expr
		Pos    ast.Pos
		Extend bool
	}
	Assign struct {
		Place, Value Expr
		Pos          ast.Pos
	} // drops the old value
	// ExprStmt evaluates X and drops the result.
	ExprStmt struct {
		X   Expr
		Pos ast.Pos
	}
	IfStmt struct {
		Cond       Expr
		Then, Else *Block
	} // Else may be nil
	// Loop runs Cond (nil = true), Body, Post. continue jumps to Post.
	Loop struct {
		Label      *Label
		Cond       Expr
		Body, Post *Block
		// Vars are those the loop's init statement declares: each round has
		// its own, so what a deferred call copied in one is free to change
		// from Post on.
		Vars []*Local
	}
	Break    struct{ Label *Label }
	Continue struct{ Label *Label }
	// Return: Cancel is set for a return caused by `?`: task scopes are cancelled
	// before they are joined.
	Return struct {
		Value  Expr
		Cancel bool
		Pos    ast.Pos
	}
	BlockStmt struct {
		Block *Block
		Label *Label
	} // Break may target Label (switch, select)
	Scope struct {
		Body *Block
		Pos  ast.Pos
	}
	Defer struct {
		Call Expr
		Pos  ast.Pos
		// Through are the references and boxes by which the call finds places
		// when it runs, so none may be pointed elsewhere after this.
		Through []*Local
	} // arguments are evaluated now: Call's Args are values
	// Repoint says that what follows points Local, a reference or box,
	// elsewhere.
	Repoint struct {
		Local *Local
		Pos   ast.Pos
	}
	// Hold says that the func made of a deferred literal is kept for later
	// with copies of variables, Captured being what it was made with. What it
	// reads of them may not change while the variable still lives: the call
	// would see the old value, and not the one at exit.
	Hold struct {
		Fn       *Func
		Captured []Expr
		// Args: the literal only makes the call the defer statement named,
		// and the own funcs written there take their values when it runs.
		Args bool
		// Loop: the defer is in a loop. If not, the function has one that is.
		Loop bool
		Pos  ast.Pos
	}
)

// Label identifies a loop or block; compare by pointer.
type Label struct{ Name string }
