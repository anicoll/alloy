package opt

import (
	"github.com/anicoll/alloy/lang/hir"
	"github.com/anicoll/alloy/lang/mir"
	"github.com/anicoll/alloy/lang/own/flow"
	"github.com/anicoll/alloy/lang/types"
)

// markCold marks functions that can only panic. A function needs a panic, no
// way to return and no loop: a server loop that never returns is not cold.
func markCold(p *mir.Program) {
	for changed := true; changed; {
		changed = false
		for _, f := range p.Funcs {
			if f.Cold || f.Extern || f == p.Main || len(f.Blocks) == 0 {
				continue
			}
			panics, other := false, false
			for _, b := range flow.NewGraph(f).Order {
				if b.Loop {
					other = true
				}
				for _, s := range b.Stmts {
					if c, ok := s.(*mir.Call); ok {
						if g := p.BySym[c.Sym]; g != nil && g.Cold && neverReturns(g) {
							panics = true
						}
					}
				}
				switch b.Term.(type) {
				case *mir.Return:
					other = true
				case *mir.Panic:
					panics = true
				}
			}
			if panics && !other {
				f.Cold, changed = true, true
			}
		}
	}
}

func neverReturns(f *mir.Func) bool {
	for _, b := range flow.NewGraph(f).Order {
		if _, ok := b.Term.(*mir.Return); ok {
			return false
		}
	}
	return true
}

// markNoAlloc marks functions that never allocate. It assumes they all don't
// and removes those that may, so that recursion does not count against itself.
// Indirect calls, extern functions and drops that run user code count as
// allocating.
func markNoAlloc(p *mir.Program) {
	no := map[*mir.Func]bool{}
	for _, f := range p.Funcs {
		no[f] = !f.Extern && len(f.Blocks) > 0
	}
	allocates := func(f *mir.Func) bool {
		for _, b := range f.Blocks {
			for _, s := range b.Stmts {
				switch s := s.(type) {
				case *mir.Call:
					if g := p.BySym[s.Sym]; s.Sym == "" || g == nil || !no[g] {
						return true
					}
				case *mir.Assign:
					if in, ok := s.X.(*mir.Intrinsic); ok {
						switch in.Op {
						case hir.MemAlloc, hir.MemRealloc, hir.DropAt, hir.IfaceMake:
							return true
						}
					}
				case *mir.Drop:
					if userDrop(f.PlaceType(s.Place), nil) {
						return true
					}
				}
			}
		}
		return false
	}
	for changed := true; changed; {
		changed = false
		for _, f := range p.Funcs {
			if no[f] && allocates(f) {
				no[f], changed = false, true
			}
		}
	}
	for _, f := range p.Funcs {
		f.Facts.NoAlloc = no[f]
	}
}

// userDrop reports whether dropping t may call a drop method or a closure's.
func userDrop(t *types.Type, seen []*types.Type) bool {
	for _, s := range seen {
		if s == t {
			return false
		}
	}
	seen = append(seen, t)
	switch t.Kind {
	case types.Func:
		return true
	case types.List, types.Box, types.Array:
		return userDrop(t.Elem, seen)
	}
	var parts []*types.Type
	switch {
	case t.Kind == types.Tuple:
		parts = t.Elems
	case t.Named != nil:
		if t.Named.DropFn != "" {
			return true
		}
		for _, f := range t.Named.Fields {
			parts = append(parts, f.Type)
		}
		for _, v := range t.Named.Variants {
			parts = append(parts, v.Types...)
		}
	}
	for _, q := range parts {
		if userDrop(q, seen) {
			return true
		}
	}
	return false
}
