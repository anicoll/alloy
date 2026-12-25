package mir

import (
	"errors"
	"fmt"

	"github.com/anicoll/alloy/lang/types"
)

// Verify checks the structural rules of the IR. It returns up to 20 problems.
func Verify(p *Program) error {
	v := &verifier{p: p}
	seen := map[string]bool{}
	for _, f := range p.Funcs {
		v.f, v.bb = f, -1
		if seen[f.Sym] {
			v.fail("duplicate function symbol")
		}
		seen[f.Sym] = true
		if p.BySym[f.Sym] != f {
			v.fail("BySym does not map to this function")
		}
		v.fn()
	}
	return errors.Join(v.errs...)
}

type verifier struct {
	p    *Program
	f    *Func
	bb   int
	at   string
	errs []error
}

func (v *verifier) fail(format string, args ...any) {
	if len(v.errs) >= 20 {
		return
	}
	where := v.f.Sym
	if v.bb >= 0 {
		where += fmt.Sprintf(" bb%d: %s", v.bb, v.at)
	}
	v.errs = append(v.errs, fmt.Errorf("mir: %s: %s", where, fmt.Sprintf(format, args...)))
}

func (v *verifier) fn() {
	f := v.f
	if f.NParams < 0 || len(f.Locals) < 1+f.NParams {
		v.fail("%d locals for %d params", len(f.Locals), f.NParams)
		return
	}
	for i, l := range f.Locals {
		if l.Type == nil {
			v.fail("local _%d has no type", i)
			return
		}
	}
	if f.Extern {
		if len(f.Blocks) != 0 {
			v.fail("extern function with a body")
		}
		return
	}
	if len(f.Blocks) == 0 {
		v.fail("no blocks")
		return
	}
	if f.IsClosure && (f.NParams == 0 || f.Locals[f.NParams].Type.Kind != types.RawPtr) {
		v.fail("closure without an env parameter")
	}
	in := map[*Block]bool{}
	for i, b := range f.Blocks {
		if b.ID != i {
			v.fail("block %d has ID %d", i, b.ID)
		}
		in[b] = true
	}
	for i, b := range f.Blocks {
		v.bb = i
		for _, s := range b.Stmts {
			v.at = stmtString(f, s)
			v.stmt(s)
		}
		if b.Term == nil {
			v.at = ""
			v.fail("not terminated")
			continue
		}
		v.at = termString(b.Term)
		for _, s := range Succs(b.Term) {
			if !in[s] {
				v.fail("jump to a block of another function, or nil")
			} else if s == f.Blocks[0] {
				v.fail("jump to the entry block")
			}
		}
		v.term(b.Term)
	}
}

// local reports whether id is in range.
func (v *verifier) local(id LocalID) bool {
	if id < 0 || int(id) >= len(v.f.Locals) {
		v.fail("local _%d out of range", id)
		return false
	}
	return true
}

// place checks p and returns its type, or nil.
func (v *verifier) place(p Place) *types.Type {
	if !v.local(p.Local) {
		return nil
	}
	t := v.f.Locals[p.Local].Type
	for _, j := range p.Proj {
		var want *types.Type
		switch j.Kind {
		case ProjField:
			switch {
			case t.Kind == types.Tuple && j.N >= 0 && j.N < len(t.Elems):
				want = t.Elems[j.N]
			case t.Kind == types.Struct && j.N >= 0 && j.N < len(t.Named.Fields):
				want = t.Named.Fields[j.N].Type
			}
		case ProjVariant:
			if t.Kind == types.Enum && j.V >= 0 && j.V < len(t.Named.Variants) {
				if ts := t.Named.Variants[j.V].Types; j.N >= 0 && j.N < len(ts) {
					want = ts[j.N]
				}
			}
		case ProjIndex:
			switch t.Kind {
			case types.List, types.Array:
				want = t.Elem
			case types.String:
				if j.Type != nil && j.Type.Kind == types.Uint8 {
					want = j.Type
				}
			}
			if it := v.operand(j.Idx); it != nil && it.Kind != types.Int64 {
				v.fail("index of type %s", it)
			}
		case ProjDeref:
			switch t.Kind {
			case types.Ref, types.Box, types.RawPtr:
				want = t.Elem
			}
		}
		if want == nil || j.Type != want {
			v.fail("bad projection %d of %s (got %v, want %v)", j.Kind, t, j.Type, want)
			return nil
		}
		t = want
	}
	return t
}

func (v *verifier) operand(o Operand) *types.Type {
	t := v.anyOperand(o)
	if t != nil && o.Kind == OpCopy && !t.IsCopy() {
		v.fail("copy of non-copy %s", t)
	}
	return t
}

func (v *verifier) anyOperand(o Operand) *types.Type {
	if o.Type == nil {
		v.fail("operand without a type")
		return nil
	}
	if o.Kind != OpConst {
		t := v.place(o.Place)
		if t != nil && t != o.Type {
			v.fail("operand type %s, place type %s", o.Type, t)
		}
		if t != nil && o.Kind == OpMove && len(o.Place.Proj) > 0 && t.IsCopy() {
			v.fail("move of copy projection")
		}
		return o.Type
	}
	ok := false
	k := o.Type.Kind
	switch o.Const.(type) {
	case nil:
		ok = true
	case bool:
		ok = k == types.Bool
	case int64, uint64:
		ok = o.Type.IsInt()
	case float64:
		ok = o.Type.IsFloat()
	case string:
		ok = k == types.String || k == types.Ref && o.Type.Elem.Kind == types.String
	case FnSym:
		ok = k == types.RawPtr
		if v.p.BySym[string(o.Const.(FnSym))] == nil {
			v.fail("unknown function %s", o.Const)
		}
	}
	if !ok {
		v.fail("constant %T for type %s", o.Const, o.Type)
	}
	return o.Type
}

func (v *verifier) want(what string, got, want *types.Type) {
	if got != nil && want != nil && got != want {
		v.fail("%s: got %s, want %s", what, got, want)
	}
}

func (v *verifier) isInt(o Operand) {
	if t := v.operand(o); t != nil && !t.IsInt() {
		v.fail("%s is not an integer", t)
	}
}

func (v *verifier) stmt(s Stmt) {
	switch s := s.(type) {
	case *Assign:
		if d := v.place(s.Dst); d != nil {
			v.rvalue(d, s.X)
		}
	case *Call:
		v.call(s)
	case *Drop:
		v.place(s.Place)
	case *Forget:
		v.local(s.Local)
	case *StorageDead:
		v.local(s.Local)
	case *Keep:
		v.local(s.Local)
	case *BoundsCheck:
		v.isInt(s.Idx)
		v.isInt(s.Len)
	case *NonZero:
		v.isInt(s.X)
	case *Hold:
		v.local(s.Holder)
		for _, a := range s.Args {
			v.anyOperand(a)
		}
	default:
		v.fail("unknown statement %T", s)
	}
}

func (v *verifier) args(what string, args []Operand, want []*types.Type) {
	if len(args) != len(want) {
		v.fail("%s: %d arguments, want %d", what, len(args), len(want))
		return
	}
	for i, a := range args {
		v.want(fmt.Sprintf("%s argument %d", what, i), v.operand(a), want[i])
	}
}

func (v *verifier) call(c *Call) {
	var params []*types.Type
	var res *types.Type
	if c.Ptr != nil {
		t := v.operand(*c.Ptr)
		if t == nil {
			return
		}
		if c.Sym != "" || t.Kind != types.Ref || t.Elem.Kind != types.Func {
			v.fail("indirect call through %s", t)
			return
		}
		params, res = t.Elem.Elems, t.Elem.Result
	} else {
		g := v.p.BySym[c.Sym]
		if g == nil || len(g.Locals) < 1+g.NParams {
			v.fail("unknown function %q", c.Sym)
			return
		}
		for _, l := range g.Locals[1 : 1+g.NParams] {
			params = append(params, l.Type)
		}
		res = g.Locals[0].Type
	}
	v.args("call", c.Args, params)
	d := v.place(c.Dst)
	if d == nil {
		return
	}
	if res.Kind == types.Void || res.Kind == types.Never {
		if d.Kind != types.Void {
			v.fail("result of a void call stored in %s", d)
		}
	} else {
		v.want("result", d, res)
	}
}

func (v *verifier) rvalue(d *types.Type, x Rvalue) {
	switch x := x.(type) {
	case *Use:
		v.want("use", v.operand(x.X), d)
	case *Unary:
		v.want("unary", v.operand(x.X), d)
	case *Binary:
		a, b := v.operand(x.X), v.operand(x.Y)
		if a == nil || b == nil {
			return
		}
		switch x.Op {
		case "<<", ">>":
			if !b.IsInt() {
				v.fail("shift by %s", b)
			}
		default:
			v.want("binary operands", b, a)
		}
		switch x.Op {
		case "==", "!=", "<", "<=", ">", ">=":
			if d.Kind != types.Bool {
				v.fail("comparison stored in %s", d)
			}
		default:
			v.want("binary", a, d)
		}
	case *Cast:
		v.operand(x.X)
		v.want("cast", x.To, d)
	case *Ref:
		if t := v.place(x.Place); t != nil && (d.Kind != types.Ref || d.Elem != t || d.Mut != x.Mut) {
			v.fail("borrow of %s (mut %v) stored in %s", t, x.Mut, d)
		}
	case *Window:
		v.isInt(x.Lo)
		v.isInt(x.Hi)
		t := v.place(x.Place)
		if t == nil {
			return
		}
		ok := d.Kind == types.Ref && (d.Mut == x.Mut || x.Mut) // an exclusive window may be read-only to its holder
		if ok {
			switch t.Kind {
			case types.String:
				ok = d.Elem == t
			case types.List, types.Array:
				ok = d.Elem.Kind == types.List && d.Elem.Elem == t.Elem
			default:
				ok = false
			}
		}
		if !ok {
			v.fail("window of %s stored in %s", t, d)
		}
	case *Aggregate:
		v.want("aggregate", x.Type, d)
		var want []*types.Type
		switch x.Type.Kind {
		case types.Struct:
			for _, f := range x.Type.Named.Fields {
				want = append(want, f.Type)
			}
		case types.Tuple:
			want = x.Type.Elems
		case types.Array:
			for range x.Type.Len {
				want = append(want, x.Type.Elem)
			}
		case types.Enum:
			if x.V < 0 || x.V >= len(x.Type.Named.Variants) {
				v.fail("variant %d of %s", x.V, x.Type)
				return
			}
			want = x.Type.Named.Variants[x.V].Types
		default:
			v.fail("aggregate of %s", x.Type)
			return
		}
		v.args("aggregate", x.Elems, want)
	case *Discr:
		if t := v.place(x.Place); t != nil && (t.Kind != types.Enum || d.Kind != types.Int64) {
			v.fail("discr of %s into %s", t, d)
		}
	case *Len:
		if t := v.place(x.Place); t != nil && (d.Kind != types.Int64 ||
			t.Kind != types.List && t.Kind != types.String && t.Kind != types.Array) {
			v.fail("len of %s into %s", t, d)
		}
	case *FuncVal:
		v.want("func value", x.Type, d)
		v.operand(x.Env)
		g := v.p.BySym[x.Sym]
		if g == nil {
			v.fail("unknown function %q", x.Sym)
		} else if x.Type.Kind != types.Func || !g.IsClosure || g.NParams != len(x.Type.Elems)+1 {
			v.fail("%s does not implement %s", x.Sym, x.Type)
		}
		if x.EnvDrop != "" && v.p.BySym[x.EnvDrop] == nil {
			v.fail("unknown env drop %q", x.EnvDrop)
		}
	case *Intrinsic:
		for _, a := range x.Args {
			v.operand(a)
		}
		if d.Kind != types.Void || x.Type != nil && x.Type.Kind != types.Void {
			v.want("intrinsic", x.Type, d)
		}
	default:
		v.fail("unknown rvalue %T", x)
	}
}

func (v *verifier) term(t Term) {
	switch t := t.(type) {
	case *Goto, *Return, *Unreachable:
	case *If:
		if c := v.operand(t.Cond); c != nil && c.Kind != types.Bool {
			v.fail("condition of type %s", c)
		}
	case *Switch:
		v.isInt(t.X)
		if len(t.Vals) != len(t.To) {
			v.fail("%d values, %d targets", len(t.Vals), len(t.To))
		}
		seen := map[int64]bool{}
		for _, x := range t.Vals {
			if seen[x] {
				v.fail("duplicate case %d", x)
			}
			seen[x] = true
		}
	case *Panic:
		if m := v.operand(t.Msg); m != nil && (m.Kind != types.Ref || m.Elem.Kind != types.String) {
			v.fail("panic message of type %s", m)
		}
	default:
		v.fail("unknown terminator %T", t)
	}
}
