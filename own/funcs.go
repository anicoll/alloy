package own

import (
	"slices"

	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/own/flow"
	"github.com/anicoll/alloy/types"
)

// Calling a closure that changes what it borrowed is an exclusive use of the
// closure: a second call inside the first, or in another task, would hold two
// exclusive borrows of the same variable. The type of a func value doesn't say
// whether it is such a closure, and a func parameter is a plain shared borrow.
// So changers finds, over the whole program, the locals that may hold or refer
// to one. For those, own treats every shared borrow of the func value, and
// every copy of such a borrow, as exclusive.
//
// Own funcs that change their captures are not included: they can be stored
// anywhere, so they carry a busy word that is tested at run time
// (hir.Func.Guarded).
//
// A call or a store can put such a closure where a &mut points, so a marked &mut
// also marks what it was taken of.
type changers struct {
	p     *mir.Program
	thunk map[string]bool // methods called through an interface value
	of    map[*mir.Func][]bool
	again bool
}

func findChangers(p *mir.Program) *changers {
	c := &changers{p: p, thunk: map[string]bool{}, of: map[*mir.Func][]bool{}}
	for _, v := range p.VTables {
		for _, sym := range v.Methods {
			c.thunk[sym] = true
		}
	}
	var fs []*mir.Func
	for _, f := range p.Funcs {
		if f.Extern || len(f.Blocks) == 0 {
			continue
		}
		for i, l := range f.Locals {
			// The env parameter of a closure stands for its captures.
			if carriesFunc(l.Type) || f.IsClosure && i == f.NParams {
				c.of[f] = make([]bool, len(f.Locals))
				fs = append(fs, f)
				break
			}
		}
	}
	for c.again = true; c.again; {
		c.again = false
		for _, f := range fs {
			c.scan(f)
		}
	}
	return c
}

// carriesFunc reports whether a func value that may borrow can be reached
// through a t. One that is stored in a list, box or struct itself never borrows
// (stored.go), but a borrow of one that is kept there may be of one that does.
func carriesFunc(t *types.Type) bool {
	return carries(t, false, map[*types.Type]bool{})
}

func carries(t *types.Type, stored bool, seen map[*types.Type]bool) bool {
	switch t.Kind {
	case types.Func:
		return !stored
	case types.Ref, types.RawPtr:
		return carries(t.Elem, false, seen)
	case types.Box, types.List:
		return carries(t.Elem, true, seen)
	case types.Array:
		return carries(t.Elem, stored, seen)
	case types.Tuple:
		return slices.ContainsFunc(t.Elems, func(t *types.Type) bool { return carries(t, stored, seen) })
	case types.Struct, types.Enum:
		if seen[t] {
			return false
		}
		seen[t] = true
		any := func(ts []*types.Type, stored bool) bool {
			return slices.ContainsFunc(ts, func(t *types.Type) bool { return carries(t, stored, seen) })
		}
		return any(t.Named.Args, stored || t.Kind == types.Struct) || t.Named.View &&
			(slices.ContainsFunc(t.Named.Fields, func(f types.Field) bool { return carries(f.Type, true, seen) }) ||
				slices.ContainsFunc(t.Named.Variants, func(v types.Variant) bool { return any(v.Types, true) }))
	}
	return false
}

// takesFunc reports whether a func value can be stored through a t.
func takesFunc(t *types.Type) bool {
	switch t.Kind {
	case types.Ref:
		return t.Mut && carriesFunc(t.Elem)
	case types.RawPtr:
		return carriesFunc(t.Elem)
	case types.Array, types.List, types.Box:
		return takesFunc(t.Elem)
	case types.Tuple:
		return slices.ContainsFunc(t.Elems, takesFunc)
	case types.Struct, types.Enum:
		return windowType(t) && carriesFunc(t) || slices.ContainsFunc(t.Named.Args, takesFunc)
	}
	return false
}

func (c *changers) mark(f *mir.Func, l mir.LocalID) {
	if set := c.of[f]; set != nil && !set[l] {
		set[l] = true
		c.again = true
	}
}

func (c *changers) scan(f *mir.Func) {
	set := c.of[f]
	has := func(o *mir.Operand) bool { return o.Kind != mir.OpConst && set[o.Place.Local] }
	flow1 := func(dst mir.LocalID) {
		if carriesFunc(f.Locals[dst].Type) {
			c.mark(f, dst)
		}
	}
	// back marks what a &mut in a marked local refers to.
	back := func(dst mir.LocalID, o *mir.Operand) {
		if o.Kind != mir.OpConst && set[dst] && takesFunc(f.Locals[dst].Type) && takesFunc(f.Locals[o.Place.Local].Type) {
			c.mark(f, o.Place.Local)
		}
	}
	task := false
	for l := range f.Locals {
		task = task || set[l] && f.Locals[l].Type.Kind == types.RawPtr // go in the library
	}
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			switch s := s.(type) {
			case *mir.Assign:
				from := false
				switch r := s.X.(type) {
				case *mir.Ref:
					from = set[r.Place.Local]
					if r.Mut && set[s.Dst.Local] && carriesFunc(f.PlaceType(r.Place)) {
						c.mark(f, r.Place.Local)
					}
				case *mir.Window:
					from = set[r.Place.Local]
				case *mir.FuncVal:
					if r.EnvDrop == "" && r.Env.Kind != mir.OpConst {
						from = has(&r.Env) || changesEnv(r.Env.Type)
						if g := c.p.BySym[r.Sym]; g != nil && has(&r.Env) {
							c.mark(g, mir.LocalID(g.NParams))
						}
					}
				default:
					flow.RvalueOperands(r, func(o *mir.Operand) {
						from = from || has(o)
						back(s.Dst.Local, o)
					})
				}
				if from {
					flow1(s.Dst.Local)
				}
				if in, ok := s.X.(*mir.Intrinsic); ok && in.Op == hir.PtrStore && from && in.Args[0].Kind != mir.OpConst {
					flow1(in.Args[0].Place.Local)
				}
			case *mir.Call:
				from := s.Ptr != nil && has(s.Ptr)
				for i := range s.Args {
					o := &s.Args[i]
					if o.Kind == mir.OpConst {
						if sym, ok := o.Const.(mir.FnSym); ok && task && s.Sym == "rt_task_new" {
							if g := c.p.BySym[string(sym)]; g != nil {
								c.mark(g, 1)
							}
						}
						continue
					}
					if !has(o) {
						continue
					}
					from = true
					if s.Sym != "" {
						c.argument(c.p.BySym[s.Sym], i)
						continue
					}
					// Any func value of this shape may be the one called.
					for _, g := range c.p.Funcs {
						if (g.IsClosure || c.thunk[g.Sym]) && i+1 < g.NParams && g.Locals[i+1].Type == f.PlaceType(o.Place) {
							c.argument(g, i)
						}
					}
				}
				if from {
					flow1(s.Dst.Local)
				}
				for i := range s.Args {
					if o := &s.Args[i]; o.Kind != mir.OpConst && (from || set[s.Dst.Local] && takesFunc(f.Locals[s.Dst.Local].Type)) && takesFunc(f.PlaceType(o.Place)) {
						c.mark(f, o.Place.Local)
					}
				}
			case *mir.Hold:
				for i := range s.Args {
					task = task || has(&s.Args[i])
				}
			}
		}
	}
}

func (c *changers) argument(g *mir.Func, i int) {
	if g != nil && !g.Extern && i < g.NParams && carriesFunc(g.Locals[i+1].Type) {
		c.mark(g, mir.LocalID(i+1))
	}
}

// changesEnv: an exclusive borrow among the captures. t is &(captures).
func changesEnv(t *types.Type) bool {
	if t == nil || t.Kind != types.Ref || t.Elem.Kind != types.Tuple {
		return false
	}
	for _, e := range t.Elem.Elems {
		if e.Kind == types.Ref && e.Mut {
			return true
		}
	}
	return false
}
