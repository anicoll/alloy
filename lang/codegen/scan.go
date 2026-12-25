package codegen

import (
	"github.com/anicoll/alloy/lang/hir"
	"github.com/anicoll/alloy/lang/mir"
)

func escapingOp(op hir.Op) bool {
	return op == hir.PtrOfPlace || op == hir.ListPtr || op == hir.StrPtr || op == hir.IfaceRef || op == hir.IfaceMethod || op == hir.IfaceRecast
}

// uses calls f for every local a statement or terminator mentions.
func uses(n any, f func(mir.LocalID)) {
	var place func(p mir.Place)
	op := func(o mir.Operand) {
		if o.Kind != mir.OpConst {
			place(o.Place)
		}
	}
	place = func(p mir.Place) {
		f(p.Local)
		for _, j := range p.Proj {
			if j.Kind == mir.ProjIndex {
				op(j.Idx)
			}
		}
	}
	ops := func(os []mir.Operand) {
		for _, o := range os {
			op(o)
		}
	}
	switch n := n.(type) {
	case *mir.Assign:
		place(n.Dst)
		switch r := n.X.(type) {
		case *mir.Use:
			op(r.X)
		case *mir.Unary:
			op(r.X)
		case *mir.Binary:
			op(r.X)
			op(r.Y)
		case *mir.Cast:
			op(r.X)
		case *mir.Ref:
			place(r.Place)
		case *mir.Window:
			place(r.Place)
			op(r.Lo)
			op(r.Hi)
		case *mir.Aggregate:
			ops(r.Elems)
		case *mir.Discr:
			place(r.Place)
		case *mir.Len:
			place(r.Place)
		case *mir.FuncVal:
			op(r.Env)
		case *mir.Intrinsic:
			ops(r.Args)
		}
	case *mir.Call:
		place(n.Dst)
		if n.Ptr != nil {
			op(*n.Ptr)
		}
		ops(n.Args)
	case *mir.Drop:
		place(n.Place)
	case *mir.BoundsCheck:
		op(n.Idx)
		op(n.Len)
	case *mir.NonZero:
		op(n.X)
	case *mir.If:
		op(n.Cond)
	case *mir.Switch:
		op(n.X)
	case *mir.Panic:
		op(n.Msg)
	case *mir.Return:
		f(0)
	}
}

// direct reports whether p names the local's own storage, not something it
// points to.
func direct(p mir.Place) bool {
	for _, j := range p.Proj {
		if j.Kind == mir.ProjDeref {
			return false
		}
	}
	return true
}

// scan fills refSrc and taken, and decides where lifetimes start.
func (e *fn) scan() {
	e.refSrc = map[mir.LocalID]mir.Place{}
	e.taken = map[mir.LocalID]bool{}
	e.mutable = map[mir.LocalID]bool{}
	e.written = map[mir.LocalID]bool{}
	sets := map[mir.LocalID]int{}
	e.sets = sets
	for _, b := range e.f.Blocks {
		for _, s := range b.Stmts {
			switch s := s.(type) {
			case *mir.Assign:
				if len(s.Dst.Proj) == 0 {
					sets[s.Dst.Local]++
				}
				switch r := s.X.(type) {
				case *mir.Ref:
					if direct(r.Place) {
						e.taken[r.Place.Local] = true
						e.mutable[r.Place.Local] = e.mutable[r.Place.Local] || r.Mut
					}
					if len(s.Dst.Proj) == 0 {
						e.refSrc[s.Dst.Local] = r.Place
					}
				case *mir.Window:
					if direct(r.Place) {
						e.taken[r.Place.Local] = true
						e.mutable[r.Place.Local] = e.mutable[r.Place.Local] || r.Mut
					}
				}
				if direct(s.Dst) {
					e.written[s.Dst.Local] = true
				}
			case *mir.Call:
				if direct(s.Dst) {
					e.written[s.Dst.Local] = true
				}
				if len(s.Dst.Proj) == 0 {
					sets[s.Dst.Local]++
				}
			}
		}
	}
	for l := range e.refSrc {
		if sets[l] != 1 {
			delete(e.refSrc, l)
		}
	}
	// A local whose address becomes a raw pointer may be used where no checker
	// sees it (closure environments, task scopes): leave its lifetime alone.
	e.escaped = map[mir.LocalID]bool{}
	for _, b := range e.f.Blocks {
		for _, s := range b.Stmts {
			a, ok := s.(*mir.Assign)
			if !ok {
				continue
			}
			if r, ok := a.X.(*mir.Intrinsic); ok && r.Op == hir.PtrOfPlace && len(r.Args) == 1 && r.Args[0].Kind != mir.OpConst {
				l := r.Args[0].Place.Local
				e.escaped[l] = true
				if src, ok := e.refSrc[l]; ok {
					e.escaped[src.Local] = true
				}
			}
		}
	}
	for l := range e.escaped {
		e.mutable[l] = true
	}
	e.lifetimes()
}

// lifetimes places llvm.lifetime markers on large locals that die with
// StorageDead, or are temporaries that end in a Forget. A start goes before a
// mention that every path reaches dead; a local mentioned where paths disagree
// gets no markers at all.
func (e *fn) lifetimes() {
	const dead, live, mixed = 1, 2, 3
	e.marked = map[mir.LocalID]bool{}
	e.starts = map[any][]mir.LocalID{}
	var cand []mir.LocalID
	seen := map[mir.LocalID]bool{}
	add := func(l mir.LocalID) {
		if int(l) > e.f.NParams && !seen[l] {
			seen[l] = true
			if t := e.f.Locals[l].Type; !isVoid(t) && e.g.size(t) >= 16 {
				cand = append(cand, l)
			}
		}
	}
	for _, b := range e.f.Blocks {
		for _, s := range b.Stmts {
			if d, ok := s.(*mir.StorageDead); ok {
				add(d.Local)
			}
		}
	}
	e.forgotten = map[mir.LocalID]bool{}
	for _, b := range e.f.Blocks {
		for _, s := range b.Stmts {
			if d, ok := s.(*mir.Forget); ok && !seen[d.Local] {
				add(d.Local)
				e.forgotten[d.Local] = true
			}
		}
	}
	for _, l := range cand {
		if e.escaped[l] {
			continue
		}
		in := map[*mir.Block]int{e.f.Blocks[0]: dead}
		var at []any
		ok := true
		flow := func(b *mir.Block, record bool) int {
			st := in[b]
			visit := func(n any) {
				switch d := n.(type) {
				case *mir.StorageDead:
					if d.Local == l {
						st = dead
					}
					return
				case *mir.Forget:
					if d.Local == l && e.forgotten[l] {
						st = dead
						return
					}
				}
				m := false
				uses(n, func(x mir.LocalID) { m = m || x == l })
				if !m {
					return
				}
				if record && st == dead {
					at = append(at, n)
					ok = ok && (!e.forgotten[l] || setsWhole(n, l))
				}
				if record && st == mixed {
					ok = false
				}
				st = live
			}
			for _, s := range b.Stmts {
				visit(s)
			}
			visit(b.Term)
			return st
		}
		for changed := true; changed; {
			changed = false
			for _, b := range e.f.Blocks {
				if in[b] == 0 {
					continue
				}
				out := flow(b, false)
				for _, s := range mir.Succs(b.Term) {
					if n := in[s] | out; n != in[s] {
						in[s] = n
						changed = true
					}
				}
			}
		}
		for _, b := range e.f.Blocks {
			if in[b] != 0 {
				flow(b, true)
			}
		}
		if ok {
			e.marked[l] = true
			for _, n := range at {
				e.starts[n] = append(e.starts[n], l)
			}
		}
	}
}

// setsWhole reports whether a statement gives all of l a new value.
func setsWhole(n any, l mir.LocalID) bool {
	switch s := n.(type) {
	case *mir.Assign:
		return s.Dst.Local == l && len(s.Dst.Proj) == 0
	case *mir.Call:
		return s.Dst.Local == l && len(s.Dst.Proj) == 0
	}
	return false
}

func (e *fn) lifetimeStart(n any) {
	for _, l := range e.starts[n] {
		e.lifetime("start", l)
	}
}

func (e *fn) lifetime(kind string, l mir.LocalID) {
	f := e.g.intrinsic("llvm.lifetime."+kind+".p0", "void", "i64 immarg, ptr nocapture")
	e.ins("call void %s(i64 %d, ptr %s)", f, e.g.size(e.f.Locals[l].Type), e.locals[l])
}
