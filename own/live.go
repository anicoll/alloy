package own

import (
	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/own/flow"
	"github.com/anicoll/alloy/types"
)

// observes reports whether dropping a value of type t can look through a
// borrow it holds: it runs user code (a drop method) or an unknown closure's.
func observes(t *types.Type, seen map[*types.Type]bool) bool {
	if seen[t] {
		return false
	}
	seen[t] = true
	switch t.Kind {
	case types.Func:
		return true
	case types.List, types.Box, types.Array:
		return observes(t.Elem, seen)
	case types.Tuple:
		for _, e := range t.Elems {
			if observes(e, seen) {
				return true
			}
		}
	case types.Struct:
		if t.Named.Iface {
			return false // it can't hold a borrow, and so neither can an error
		}
		if t.Named.DropFn != "" {
			return true
		}
		for _, f := range t.Named.Fields {
			if observes(f.Type, seen) {
				return true
			}
		}
	case types.Enum:
		if t.Named.DropFn != "" {
			return true
		}
		for _, v := range t.Named.Variants {
			for _, e := range v.Types {
				if observes(e, seen) {
					return true
				}
			}
		}
	}
	return false
}

// dropUses marks the locals whose Drop counts as a use of what they borrow.
// A func local that only ever holds closures without a heap environment has a
// drop that does nothing.
func dropUses(f *mir.Func, g *flow.Graph) []bool {
	out := make([]bool, len(f.Locals))
	for i, l := range f.Locals {
		out[i] = observes(l.Type, map[*types.Type]bool{})
	}
	// plain: every definition is an environment without a drop.
	plain := make([]bool, len(f.Locals))
	for i, l := range f.Locals {
		plain[i] = l.Type.Kind == types.Func && (i == 0 || i > f.NParams)
	}
	for changed := true; changed; {
		changed = false
		not := func(l mir.LocalID) {
			if plain[l] {
				plain[l] = false
				changed = true
			}
		}
		for _, b := range g.Order {
			for _, s := range b.Stmts {
				switch s := s.(type) {
				case *mir.Assign:
					switch r := s.X.(type) {
					case *mir.FuncVal:
						if r.EnvDrop != "" {
							not(s.Dst.Local)
						}
					case *mir.Use:
						if r.X.Kind == mir.OpConst || len(r.X.Place.Proj) > 0 || !plain[r.X.Place.Local] {
							not(s.Dst.Local)
						}
					default:
						not(s.Dst.Local)
					}
				case *mir.Call:
					not(s.Dst.Local)
				}
				// A mutable borrow lets someone else replace the value.
				if a, ok := s.(*mir.Assign); ok {
					if r, ok := a.X.(*mir.Ref); ok && r.Mut {
						not(r.Place.Local)
					}
				}
			}
		}
	}
	for i := range out {
		if plain[i] {
			out[i] = false
		}
	}
	return out
}

type liveness struct {
	f     *mir.Func
	drops []bool
	gone  map[*mir.Drop]bool
	in    map[*mir.Block]flow.Bits
}

// step updates the set of live locals backwards over one statement.
func (lv *liveness) step(live flow.Bits, s mir.Stmt) {
	switch s := s.(type) {
	case *mir.Forget:
		live.Clear(int(s.Local))
		return
	case *mir.Keep:
		live.Set(int(s.Local))
		return
	}
	defs, uses := lv.defsUses(s)
	for _, d := range defs {
		live.Clear(int(d))
	}
	for _, u := range uses {
		live.Set(int(u))
	}
}

func (lv *liveness) defsUses(s mir.Stmt) (defs, uses []mir.LocalID) {
	if k, ok := s.(*mir.Keep); ok {
		return nil, []mir.LocalID{k.Local}
	}
	if d, ok := s.(*mir.Drop); ok && lv.gone[d] {
		return nil, nil
	}
	flow.Stmt(s, func(p mir.Place, a flow.Acc, _ *mir.Operand) {
		switch {
		case a == flow.Dead, a == flow.Write && len(p.Proj) == 0:
			defs = append(defs, p.Local)
		case a == flow.Drop && !lv.drops[p.Local]:
		default:
			uses = append(uses, p.Local)
		}
	})
	return
}

func (lv *liveness) atEnd(b *mir.Block) flow.Bits {
	live := flow.NewBits(len(lv.f.Locals))
	for _, n := range mir.Succs(b.Term) {
		or(live, lv.in[n])
	}
	if _, ok := b.Term.(*mir.Return); ok && lv.f.Locals[0].Type.Kind != types.Void {
		live.Set(0)
	}
	flow.Term(b.Term, func(p mir.Place, _ flow.Acc, _ *mir.Operand) { live.Set(int(p.Local)) })
	return live
}

func solveLiveness(f *mir.Func, g *flow.Graph, gone map[*mir.Drop]bool) *liveness {
	lv := &liveness{f: f, drops: dropUses(f, g), gone: gone, in: map[*mir.Block]flow.Bits{}}
	for changed := true; changed; {
		changed = false
		for i := len(g.Order) - 1; i >= 0; i-- {
			b := g.Order[i]
			live := lv.atEnd(b)
			for j := len(b.Stmts) - 1; j >= 0; j-- {
				lv.step(live, b.Stmts[j])
			}
			if old := lv.in[b]; old == nil {
				lv.in[b] = live
				changed = true
			} else if old.Or(live) {
				changed = true
			}
		}
	}
	return lv
}
