package check

import (
	"cmp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/anicoll/alloy/ast"
	"github.com/anicoll/alloy/types"
)

// Span is a stretch of a file, from Pos up to End. A zero End leaves it to the
// reader to find the bracket that closes what Pos is in.
type Span struct{ Pos, End ast.Pos }

// Info is what editor tools want to know about a program. Set Input.Info to
// have Check fill it in; it stays usable when the program has errors. The
// positions are approximate: a name is the first token spelt Name at or a few
// tokens after Pos.
type Info struct {
	Refs []Ref
	// Dots gives the type of x at the "." of x.name.
	Dots map[ast.Pos]*types.Type
	// Unchecked lists generic functions that nothing instantiates, so nothing
	// inside them was looked at.
	Unchecked []*ast.FuncDecl
	// Skipped lists, in order, the arms of shape patterns that no instance has
	// checked: the arm of a match, the block of an if or for.
	Skipped []Span
	// FuncUses works out what each declared function reaches of the system,
	// by where it is declared, the first time it is asked: it lowers the
	// program, which is too slow for every analysis. Generic functions that
	// nothing instantiates have no entry.
	FuncUses func() map[ast.Pos]FuncUse

	c *checker
}

// RefKind says what a name stands for.
type RefKind int

const (
	RefLocal RefKind = iota
	RefParam
	RefConst
	RefFunc
	RefMethod
	RefField
	RefType
	RefVariant
)

// Ref is one place where a name is declared or used.
type Ref struct {
	Pos    ast.Pos
	Name   string
	Def    ast.Pos // where it is declared
	Kind   RefKind
	Detail string // "count int (borrowed)"; "" for functions and types
	Decl   bool   // this is the declaration

	v *variable // of a local or parameter, described at the end
}

func (c *checker) note(r Ref) {
	if c.ix != nil && r.Name != "" && r.Name != "_" {
		c.ix.Refs = append(c.ix.Refs, r)
	}
}

func (c *checker) noteDot(pos ast.Pos, t *types.Type) {
	if c.ix != nil && t != nil && t != c.bad {
		c.ix.Dots[pos] = t
	}
}

// describeVar is the hover text of a variable.
func (c *checker) describeVar(v *variable) (string, RefKind) {
	t, kind, mode := v.t, RefLocal, ""
	if t == nil || t == c.bad {
		return v.name, kind
	}
	switch {
	case v.param >= 0:
		kind = RefParam
		switch {
		case t.Kind == types.Ref && t.Mut:
			t, mode = t.Elem, "mut: an exclusive borrow"
		case t.Kind == types.Ref:
			t, mode = t.Elem, "borrowed: read only"
		case c.isCopy(t):
			mode = "a copy"
		default:
			mode = "own: the function owns it"
		}
	case t.Kind == types.Ref && t.Mut:
		t, mode = t.Elem, "borrows mutably"
	case t.Kind == types.Ref:
		t, mode = t.Elem, "borrows"
	case c.isCopy(t):
		mode = "a copy"
	default:
		mode = "owned"
	}
	s := v.name + " " + c.ts(t)
	if mode != "" {
		s += "  // " + mode
	}
	return s, kind
}

func (c *checker) noteVar(v *variable, pos ast.Pos, decl bool) {
	if c.ix == nil || v == nil {
		return
	}
	c.note(Ref{Pos: pos, Name: v.name, Def: v.pos, Decl: decl, v: v})
}

func (c *checker) noteFunc(fo *funcObj, pos ast.Pos) {
	if c.ix == nil || fo == nil || fo.d == nil {
		return
	}
	k := RefFunc
	if fo.d.Recv != nil {
		k = RefMethod
	}
	c.note(Ref{Pos: pos, Name: fo.d.Name, Def: fo.d.Pos, Kind: k})
}

func (c *checker) noteField(t *types.Type, i int, pos ast.Pos) {
	if c.ix == nil || t.Named == nil || i >= len(t.Named.Fields) {
		return
	}
	o := origin(t)
	if o == nil {
		return
	}
	st, ok := o.d.Type.(*ast.StructType)
	if !ok || i >= len(st.Fields) {
		return
	}
	f := t.Named.Fields[i]
	c.note(Ref{Pos: pos, Name: f.Name, Def: st.Fields[i].Pos, Kind: RefField, Detail: f.Name + " " + c.ts(f.Type) + "  // field of " + c.ts(t)})
}

func (c *checker) noteVariant(t *types.Type, i int, pos ast.Pos) {
	if c.ix == nil || t == nil || t.Named == nil || i < 0 || i >= len(t.Named.Variants) {
		return
	}
	o := origin(t)
	if o == nil {
		return
	}
	en, ok := o.d.Type.(*ast.EnumType)
	if !ok || i >= len(en.Variants) {
		return
	}
	v := t.Named.Variants[i]
	s := c.ts(t) + "." + v.Name
	if len(v.Types) > 0 {
		var ps []string
		for _, p := range v.Types {
			ps = append(ps, c.ts(p))
		}
		s += "(" + strings.Join(ps, ", ") + ")"
	}
	c.note(Ref{Pos: pos, Name: v.Name, Def: en.Variants[i].Pos, Kind: RefVariant, Detail: s})
}

// finishInfo records what is only known once everything has been checked.
func (c *checker) finishInfo() {
	if c.ix == nil {
		return
	}
	c.ix.c = c
	// What a variable is (a parameter, say) is settled after it is declared.
	for i := range c.ix.Refs {
		if r := &c.ix.Refs[i]; r.v != nil {
			r.Detail, r.Kind = c.describeVar(r.v)
		}
	}
	for _, p := range c.pkgList {
		if p.kind != pkgUser {
			continue
		}
		for _, fo := range p.funcs {
			if len(fo.tparams) > 0 && len(fo.insts) == 0 {
				c.ix.Unchecked = append(c.ix.Unchecked, fo.d)
			}
		}
	}
	for s, checked := range c.arms {
		if !checked {
			c.ix.Skipped = append(c.ix.Skipped, s)
		}
	}
	slices.SortFunc(c.ix.Skipped, func(s, t Span) int {
		a, b := s.Pos, t.Pos
		return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Col, b.Col))
	})
}

// Member is something that can follow "x.".
type Member struct {
	Name   string
	Field  bool
	Def    ast.Pos
	Detail string // the type of a field
}

// Members lists the fields and methods of a value of type t, through borrows
// and boxes. It is for use after Check has returned.
func (in *Info) Members(t *types.Type) (out []Member) {
	c := in.c
	if c == nil || t == nil {
		return nil
	}
	defer func() {
		if recover() != nil { // a half-built program
			out = nil
		}
	}()
	seen := map[string]bool{}
	var names []string
	for n := range c.methods {
		names = append(names, n)
	}
	sort.Strings(names)
	for ; t != nil; t = t.Elem {
		switch t.Kind {
		case types.Struct:
			for i, f := range t.Named.Fields {
				if seen[f.Name] {
					continue
				}
				seen[f.Name] = true
				m := Member{Name: f.Name, Field: true, Detail: c.ts(f.Type)}
				if o := origin(t); o != nil {
					if st, ok := o.d.Type.(*ast.StructType); ok && i < len(st.Fields) {
						m.Def = st.Fields[i].Pos
					}
				}
				out = append(out, m)
			}
		case types.Tuple:
			for i, e := range t.Elems {
				out = append(out, Member{Name: strconv.Itoa(i), Field: true, Detail: c.ts(e)})
			}
		}
		if t.Kind != types.Ref {
			if c.isIface(t) {
				if info := c.ifaces[t]; info != nil {
					for _, m := range info.decl.Methods {
						if !seen[m.Name] {
							seen[m.Name] = true
							out = append(out, Member{Name: m.Name, Def: m.Pos})
						}
					}
				}
			} else {
				for _, n := range names {
					if seen[n] || strings.HasPrefix(n, "__") {
						continue
					}
					h := c.method(t, n)
					if h.obj == nil {
						h = c.method(c.base(t), n)
					}
					if h.obj != nil && h.obj.d != nil {
						seen[n] = true
						out = append(out, Member{Name: n, Def: h.obj.d.Pos})
					}
				}
			}
		}
		if t.Kind != types.Ref && t.Kind != types.Box {
			break
		}
	}
	return out
}
