// Package ast is the syntax tree the parser builds and the checker reads.
package ast

import "fmt"

// Pos is a source position. File indexes Program-wide file names.
type Pos struct {
	File string
	Line int
	Col  int
	// In is set by the optimiser on code it copied from another function.
	In *Inlined
}

// Inlined is one copy of a function's body inside another function.
type Inlined struct {
	Sym  string // the function copied
	Decl Pos    // and where it is declared
	Call Pos    // the call the copy replaced
}

func (p Pos) String() string { return fmt.Sprintf("%s:%d:%d", p.File, p.Line, p.Col) }

type File struct {
	Path    string
	Package string
	Imports []*Import
	Decls   []Decl
}

type Import struct {
	Pos  Pos
	Name string // local name if renamed, else ""
	Path string
}

type Decl interface{ declNode() }

// Mode is how a parameter or receiver takes its argument.
type Mode int

const (
	ModeBorrow Mode = iota // x T
	ModeMut                // x mut T
	ModeOwn                // x own T
)

type TypeParam struct {
	Pos        Pos
	Name       string
	Constraint TypeExpr // Named "any", "comparable", "ordered", "number" or an interface
}

type Param struct {
	Pos      Pos
	Name     string // "" or "_" if unnamed
	Mode     Mode
	Type     TypeExpr
	Variadic bool // Type is the *ListType of "...T"
}

type FuncDecl struct {
	Pos        Pos
	Name       string
	Extern     bool
	Recv       *Param      // nil for functions
	TypeParams []TypeParam // from func F[T any](..) or the prefix form func [T any] (r R) m(..)
	Params     []Param
	Result     TypeExpr // nil if none; several results are a *TupleType
	Body       *Block   // nil if Extern
	Doc        string   // the // comment lines directly above the declaration, joined by newlines
}

type TypeDecl struct {
	Pos        Pos
	Name       string
	TypeParams []TypeParam
	Type       TypeExpr // *StructType, *EnumType, *InterfaceType or any other type
	Alias      bool     // type A = B
	Doc        string   // the // comment lines directly above the declaration, joined by newlines
}

// ConstDecl is one name of a const declaration. In a group, an omitted value
// repeats the previous expression; Iota is the index in the group.
type ConstDecl struct {
	Pos   Pos
	Name  string
	Type  TypeExpr // may be nil
	Value Expr
	Iota  int
	Doc   string // the // comment lines directly above the declaration, joined by newlines
}

func (*FuncDecl) declNode()  {}
func (*TypeDecl) declNode()  {}
func (*ConstDecl) declNode() {}

// ---- types ----

type TypeExpr interface{ Position() Pos }

type (
	NamedType struct { // User, pkg.User, Stack[int], Option[T]
		Pos  Pos
		Pkg  string
		Name string
		Args []TypeExpr
	}
	ListType struct {
		Pos  Pos
		Elem TypeExpr
	}
	ArrayType struct {
		Pos  Pos
		Len  Expr // nil for [...]T
		Elem TypeExpr
	}
	MapType struct {
		Pos        Pos
		Key, Value TypeExpr
	}
	ChanType struct {
		Pos  Pos
		Elem TypeExpr
	}
	BoxType struct {
		Pos  Pos
		Elem TypeExpr
	} // *T
	RefType struct {
		Pos  Pos
		Mut  bool
		Elem TypeExpr
	} // &T, &mut T
	TupleType struct {
		Pos   Pos
		Elems []TypeExpr
	} // (A, B); empty = void
	FuncType struct {
		Pos    Pos
		Params []Param
		Result TypeExpr
	}

	StructType struct {
		Pos    Pos
		Fields []Field
	}
	EnumType struct {
		Pos      Pos
		Variants []Variant
	}
	InterfaceType struct {
		Pos     Pos
		Methods []*FuncDecl
		Embeds  []TypeExpr // interfaces whose methods it has too
	} // no Body; Recv is nil, or has only Mode mut
)

type Field struct {
	Pos      Pos
	Name     string
	Type     TypeExpr
	Embedded bool   // written as a type only; Name is the type's name
	Tag      string // the decoded struct tag, or ""
	// TagText is the tag as written, for printing.
	TagText string
}

type Variant struct {
	Pos   Pos
	Name  string
	Types []TypeExpr
}

func (t *NamedType) Position() Pos     { return t.Pos }
func (t *ListType) Position() Pos      { return t.Pos }
func (t *ArrayType) Position() Pos     { return t.Pos }
func (t *MapType) Position() Pos       { return t.Pos }
func (t *ChanType) Position() Pos      { return t.Pos }
func (t *BoxType) Position() Pos       { return t.Pos }
func (t *RefType) Position() Pos       { return t.Pos }
func (t *TupleType) Position() Pos     { return t.Pos }
func (t *FuncType) Position() Pos      { return t.Pos }
func (t *StructType) Position() Pos    { return t.Pos }
func (t *EnumType) Position() Pos      { return t.Pos }
func (t *InterfaceType) Position() Pos { return t.Pos }

// ---- expressions ----

type Expr interface{ Position() Pos }

type LitKind int

const (
	IntLit LitKind = iota
	FloatLit
	StringLit
	RuneLit
)

type (
	Ident struct {
		Pos  Pos
		Name string
		// Source, of a name the checker made up, is the code it stands for.
		Source string
	}
	// BasicLit: Text is the source text for numbers. Str is the decoded value of
	// a string; Rune the decoded value of a rune.
	BasicLit struct {
		Pos  Pos
		Kind LitKind
		Text string
		Str  string
		Rune rune
	}
	// CompositeLit: T{..}. Type is nil for an inner literal with elided type.
	CompositeLit struct {
		Pos   Pos
		Type  TypeExpr
		Elems []KeyedElem
	}
	// FuncLit: with Expr set it is the short form func(x) => expr, Body is nil and
	// a parameter without a written type has Type nil.
	FuncLit struct {
		Pos  Pos
		Own  bool
		Type *FuncType
		Body *Block
		Expr Expr
	}
	Selector struct {
		Pos  Pos
		X    Expr
		Name string
	} // x.f, pkg.F, Enum.Variant, tuple x.0
	Index struct {
		Pos  Pos
		X    Expr
		Args []Expr
	} // x[i]; also F[int, string] when Args parse as expressions
	Slice struct {
		Pos       Pos
		X, Lo, Hi Expr
	} // Lo, Hi may be nil
	Call struct {
		Pos    Pos
		Fun    Expr
		Args   []Expr
		Spread bool
	} // Spread: last arg has "..."
	Unary struct {
		Pos Pos
		Op  string
		X   Expr
	} // - + ! ^ & <- *
	Binary struct {
		Pos  Pos
		Op   string
		X, Y Expr
	}
	Try struct {
		Pos Pos
		X   Expr
	} // x?
	Tuple struct {
		Pos   Pos
		Elems []Expr
	}
	Go struct {
		Pos  Pos
		Call *Call
	} // go f(x)
	Match struct {
		Pos  Pos
		X    Expr
		Arms []*Arm
	}
	// TypeExprE wraps a type used where an expression is expected: []byte(s),
	// make([]T, n), F[[]int](x), size_of[T]().
	TypeExprE struct {
		Pos  Pos
		Type TypeExpr
	}
	// BlockExpr is a block used as a value (match arm). Its value is its last
	// statement when that is an ExprStmt.
	BlockExpr struct {
		Pos   Pos
		Block *Block
	}
	// StmtExpr is a statement used as a match arm: return, break, continue,
	// assignment and so on.
	StmtExpr struct {
		Pos  Pos
		Stmt Stmt
	}
)

type KeyedElem struct {
	Key   Expr // nil if positional; an *Ident for struct fields
	Value Expr
}

type Arm struct {
	Pos   Pos
	Pat   Pattern
	Guard Expr // may be nil
	Body  Expr
}

func (e *Ident) Position() Pos        { return e.Pos }
func (e *BasicLit) Position() Pos     { return e.Pos }
func (e *CompositeLit) Position() Pos { return e.Pos }
func (e *FuncLit) Position() Pos      { return e.Pos }
func (e *Selector) Position() Pos     { return e.Pos }
func (e *Index) Position() Pos        { return e.Pos }
func (e *Slice) Position() Pos        { return e.Pos }
func (e *Call) Position() Pos         { return e.Pos }
func (e *Unary) Position() Pos        { return e.Pos }
func (e *Binary) Position() Pos       { return e.Pos }
func (e *Try) Position() Pos          { return e.Pos }
func (e *Tuple) Position() Pos        { return e.Pos }
func (e *Go) Position() Pos           { return e.Pos }
func (e *Match) Position() Pos        { return e.Pos }
func (e *TypeExprE) Position() Pos    { return e.Pos }
func (e *BlockExpr) Position() Pos    { return e.Pos }
func (e *StmtExpr) Position() Pos     { return e.Pos }

// ---- patterns ----

type Pattern interface{ Position() Pos }

type (
	WildPat struct{ Pos Pos }
	// BindPat is a bare name. The checker turns it into a variant pattern when
	// the name is a variant without payload of the matched enum.
	BindPat struct {
		Pos  Pos
		Name string
	}
	LitPat struct {
		Pos Pos
		X   Expr
	} // literal, negated literal or constant
	// VariantPat: Some(x), Shape.Circle(r), Shape.Empty
	VariantPat struct {
		Pos  Pos
		Enum TypeExpr
		Name string
		Args []Pattern
	}
	TuplePat struct {
		Pos   Pos
		Elems []Pattern
	}
	OrPat struct {
		Pos  Pos
		Alts []Pattern
	}
	// TypePat is "c Circle": the type an interface value holds. Bind is a WildPat
	// or a BindPat.
	TypePat struct {
		Pos  Pos
		Bind Pattern
		Type TypeExpr
	}
	// StructPat is User{Name: n, ..} or User{n, a}. Rest: written with "..".
	StructPat struct {
		Pos    Pos
		Type   TypeExpr
		Fields []FieldPat
		Rest   bool
	}
)

// FieldPat is one field of a StructPat; Name is "" if positional.
type FieldPat struct {
	Pos  Pos
	Name string
	Pat  Pattern
}

func (p *TypePat) Position() Pos   { return p.Pos }
func (p *StructPat) Position() Pos { return p.Pos }

func (p *WildPat) Position() Pos    { return p.Pos }
func (p *BindPat) Position() Pos    { return p.Pos }
func (p *LitPat) Position() Pos     { return p.Pos }
func (p *VariantPat) Position() Pos { return p.Pos }
func (p *TuplePat) Position() Pos   { return p.Pos }
func (p *OrPat) Position() Pos      { return p.Pos }

// ---- statements ----

type Stmt interface{ Position() Pos }

type Block struct {
	Pos    Pos
	End    Pos
	Stmts  []Stmt
	Labels map[string]bool // unused by the parser; reserved
}

type (
	ExprStmt struct{ X Expr }
	// VarStmt: var a, b T = x  |  a, b := x. Type nil if inferred, Values empty if absent.
	VarStmt struct {
		Pos    Pos
		Names  []string
		Type   TypeExpr
		Values []Expr
		Short  bool
	}
	ConstStmt struct {
		Pos   Pos
		Decls []*ConstDecl
	}
	// LetStmt: Pat := X with a struct or tuple pattern.
	LetStmt struct {
		Pos Pos
		Pat Pattern
		X   Expr
	}
	TypeStmt struct {
		Pos   Pos
		Decls []*TypeDecl
	}
	// FuncStmt is func name(..) {..} inside a function.
	FuncStmt struct {
		Pos  Pos
		Name string
		Lit  *FuncLit
	}
	// LabeledBlock: name: { .. }, which break name leaves.
	LabeledBlock struct {
		Pos   Pos
		Label string
		Body  *Block
	}
	// AssignStmt: Op "=" or "+=", "-=", ... Lhs may contain an Ident "_".
	AssignStmt struct {
		Pos Pos
		Lhs []Expr
		Op  string
		Rhs []Expr
	}
	IncDecStmt struct {
		Pos Pos
		X   Expr
		Inc bool
	}
	SendStmt struct {
		Pos         Pos
		Chan, Value Expr
	}
	// IfStmt: if Init; Cond {..}  or  if Pat := X {..} (Pat != nil, Cond nil).
	IfStmt struct {
		Pos  Pos
		Init Stmt
		Cond Expr
		Pat  Pattern
		X    Expr
		Then *Block
		Else Stmt
	} // Else: *IfStmt or *Block
	// ForStmt: all of for {..}, for Cond, for Init; Cond; Post, for Pat := X.
	ForStmt struct {
		Pos   Pos
		Label string
		Init  Stmt
		Cond  Expr
		Post  Stmt
		Pat   Pattern
		X     Expr
		Body  *Block
	}
	// RangeStmt: for Key, Value := range X. Key/Value "" if absent. A struct or
	// tuple pattern in one's place is in KeyPat or ValuePat.
	RangeStmt struct {
		Pos              Pos
		Label            string
		Key, Value       string
		KeyPat, ValuePat Pattern
		X                Expr
		Body             *Block
	}
	SwitchStmt struct {
		Pos   Pos
		Label string
		Init  Stmt
		Tag   Expr
		Cases []*SwitchCase
	}
	SelectStmt struct {
		Pos   Pos
		Label string
		Cases []*SelectCase
	}
	ReturnStmt struct {
		Pos    Pos
		Values []Expr
	}
	BranchStmt struct {
		Pos   Pos
		Tok   string
		Label string
	} // break, continue
	DeferStmt struct {
		Pos  Pos
		Call *Call
	}
	ScopeStmt struct {
		Pos  Pos
		Body *Block
	}
)

type SwitchCase struct {
	Pos     Pos
	Default bool
	Values  []Expr
	Body    *Block
}

// SelectCase: exactly one of Default, Send (Chan, Value) or receive (Chan, Name).
type SelectCase struct {
	Pos     Pos
	Default bool
	Send    bool
	Chan    Expr
	Value   Expr
	Name    string // received Option[T], "" if unused
	Body    *Block
}

func (s *Block) Position() Pos     { return s.Pos }
func (s *ExprStmt) Position() Pos  { return s.X.Position() }
func (s *VarStmt) Position() Pos   { return s.Pos }
func (s *ConstStmt) Position() Pos { return s.Pos }
func (s *LetStmt) Position() Pos   { return s.Pos }
func (s *TypeStmt) Position() Pos  { return s.Pos }
func (s *FuncStmt) Position() Pos  { return s.Pos }
func (s *LabeledBlock) Position() Pos {
	return s.Pos
}
func (s *AssignStmt) Position() Pos { return s.Pos }
func (s *IncDecStmt) Position() Pos { return s.Pos }
func (s *SendStmt) Position() Pos   { return s.Pos }
func (s *IfStmt) Position() Pos     { return s.Pos }
func (s *ForStmt) Position() Pos    { return s.Pos }
func (s *RangeStmt) Position() Pos  { return s.Pos }
func (s *SwitchStmt) Position() Pos { return s.Pos }
func (s *SelectStmt) Position() Pos { return s.Pos }
func (s *ReturnStmt) Position() Pos { return s.Pos }
func (s *BranchStmt) Position() Pos { return s.Pos }
func (s *DeferStmt) Position() Pos  { return s.Pos }
func (s *ScopeStmt) Position() Pos  { return s.Pos }
