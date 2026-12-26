package opt

import (
	"github.com/anicoll/alloy/hir"
	"github.com/anicoll/alloy/mir"
	"github.com/anicoll/alloy/own/flow"
	"github.com/anicoll/alloy/types"
)

const (
	maxFrameBytes = 1024 // of boxes and environments in one frame
	// In a function that may call itself, so that a deep recursion doesn't need
	// much more stack than before. A task has 256 KiB.
	maxRecursiveBytes = 64
)

// framer puts boxes and environments of own closures in the frame.
//
// The allocation and the free of a heap block become the start and the end of
// the storage of a local. That is the same program as long as
//
//   - the block is freed before the function returns, by this function or by a
//     function it calls: the owner is never moved to where it could stay (the
//     result, a field, an element, a capture, a raw pointer, a task or a
//     parameter that may keep it), and nobody gets an exclusive borrow of the
//     owner itself, with which it could be swapped for another;
//   - the block isn't allocated again before it is freed. One local can stand
//     for one block at a time only, so where that may happen in a loop
//     (prev = cur; cur = box(i)) the block stays on the heap.
//
// Borrows of the content need no look: whoever holds one, a task included, had
// to be done before the free, and the free is where it was. Panics don't
// unwind, and tasks and generators run on stacks of their own that live until
// their function returns.
type framer struct {
	p       *mir.Program
	keeps   map[*mir.Func][]bool // per parameter: a func value may stay behind
	recurse map[*mir.Func]bool
}

func newFramer(p *mir.Program) *framer {
	fr := &framer{p: p, keeps: map[*mir.Func][]bool{}, recurse: recursive(p)}
	for _, f := range p.Funcs {
		if f.Extern || len(f.Blocks) == 0 {
			continue
		}
		k := make([]bool, f.NParams)
		for i := range k {
			k[i] = f.Locals[i+1].Type.Kind != types.Func
		}
		fr.keeps[f] = k
	}
	// Assume that no func value stays, and take back what turns out wrong.
	for changed := true; changed; {
		changed = false
		for _, f := range p.Funcs {
			for i, k := range fr.keeps[f] {
				if !k && fr.follow(f, mir.LocalID(i+1), nil) == nil {
					fr.keeps[f][i], changed = true, true
				}
			}
		}
	}
	return fr
}

// site is one heap block: the allocation p, and the statement that gives it to
// its owner.
type site struct {
	alloc *mir.Assign // p = mem_alloc[T](1)
	owner *mir.Assign // b = p as *T, or f = func .. env=raw
	elem  *types.Type
}

func (fr *framer) run(f *mir.Func) {
	budget := int64(maxFrameBytes)
	if fr.recurse[f] {
		budget = maxRecursiveBytes
	}
	for _, s := range findSites(f) {
		size := frameSize(s.elem)
		if size <= 0 || size > maxStackBytes || size > budget {
			continue
		}
		end := fr.follow(f, s.owner.Dst.Local, s.owner)
		if end == nil || !end.freeBefore(f, s.alloc) {
			continue
		}
		budget -= size
		fr.place(f, s, end)
	}
}

// findSites finds what lower makes of box(v), &T{..} and own func(..) {..}.
func findSites(f *mir.Func) []site {
	n := len(f.Locals)
	defs, uses := make([]int, n), make([]int, n)
	count(f, defs, uses)
	once := func(l mir.LocalID, u int) bool { return int(l) > f.NParams && defs[l] == 1 && uses[l] == u }
	var out []site
	for _, b := range f.Blocks {
		for i, s := range b.Stmts {
			a, in := intrinsicOf(s, hir.MemAlloc)
			if in == nil || len(a.Dst.Proj) != 0 || len(in.TArgs) != 1 || len(in.Args) != 1 || !oneBlock(in.Args[0]) || !once(a.Dst.Local, 2) {
				continue
			}
			p, elem := a.Dst.Local, in.TArgs[0]
			var stored bool
			var raw mir.LocalID // of a closure
			for _, s := range b.Stmts[i+1:] {
				if _, in := intrinsicOf(s, hir.PtrStore); in != nil && isWhole(in.Args[0], p) {
					stored = true
					continue
				}
				o, ok := s.(*mir.Assign)
				if !ok || !stored || len(o.Dst.Proj) != 0 {
					continue
				}
				if c, ok := o.X.(*mir.Cast); ok && isWhole(c.X, p) {
					if c.To.Kind == types.Box && c.To.Elem == elem {
						out = append(out, site{a, o, elem})
						break
					}
					if c.To.Kind != types.RawPtr || !once(o.Dst.Local, 1) {
						break
					}
					raw = o.Dst.Local
				}
				if v, ok := o.X.(*mir.FuncVal); ok && raw != 0 && isWhole(v.Env, raw) {
					if v.EnvDrop != "" {
						out = append(out, site{a, o, elem})
					}
					break
				}
			}
		}
	}
	return out
}

func count(f *mir.Func, defs, uses []int) {
	visit := func(p mir.Place, a flow.Acc, _ *mir.Operand) {
		switch {
		case a == flow.Write && len(p.Proj) == 0:
			defs[p.Local]++
		case a != flow.Dead:
			uses[p.Local]++
		}
	}
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			flow.Stmt(s, visit)
			switch s := s.(type) {
			case *mir.Forget:
				uses[s.Local]++
			case *mir.Hold:
				for i := range s.Args {
					flow.Operand(&s.Args[i], visit)
				}
			}
		}
		flow.Term(b.Term, visit)
	}
}

func intrinsicOf(s mir.Stmt, op hir.Op) (*mir.Assign, *mir.Intrinsic) {
	if a, ok := s.(*mir.Assign); ok {
		if in, ok := a.X.(*mir.Intrinsic); ok && in.Op == op {
			return a, in
		}
	}
	return nil, nil
}

func oneBlock(o mir.Operand) bool { return o.Kind == mir.OpConst && o.Const == any(int64(1)) }

func isWhole(o mir.Operand, l mir.LocalID) bool {
	return o.Kind != mir.OpConst && o.Place.Local == l && len(o.Place.Proj) == 0
}

// owners are the locals the owner of one block passes through, and the
// statements that free the block.
type owners struct {
	in    map[mir.LocalID]bool
	calls map[mir.Stmt]bool // hand it to a function that drops it
	shell map[mir.Stmt]bool // the cast and the mem_free of a box whose content was moved out
}

// follow finds the owners of the block that l gets, by def or as a parameter
// (def nil). It returns nil if the block may outlive the function or if one of
// the locals may own another one.
func (fr *framer) follow(f *mir.Func, l mir.LocalID, def *mir.Assign) *owners {
	if def != nil && int(l) <= f.NParams {
		return nil
	}
	o := &owners{in: map[mir.LocalID]bool{l: true}, calls: map[mir.Stmt]bool{}, shell: map[mir.Stmt]bool{}}
	box := f.Locals[l].Type.Kind == types.Box
	for grown := true; grown; {
		grown = false
		ok := true
		for _, b := range f.Blocks {
			for i, s := range b.Stmts {
				moved := false // the one move in s is accounted for
				switch s := s.(type) {
				case *mir.Assign:
					switch x := s.X.(type) {
					case *mir.Use:
						from, whole := x.X, len(s.Dst.Proj) == 0
						if from.Kind == mir.OpMove && len(from.Place.Proj) == 0 && o.in[from.Place.Local] {
							to := s.Dst.Local
							if !whole || int(to) <= f.NParams || f.Locals[to].Type != f.Locals[l].Type {
								return nil
							}
							if !o.in[to] {
								o.in[to], grown = true, true
							}
							moved = true
						}
						if whole && o.in[s.Dst.Local] && !moved {
							return nil
						}
					case *mir.Cast:
						if x.X.Kind == mir.OpMove && len(x.X.Place.Proj) == 0 && o.in[x.X.Place.Local] && box {
							free := shellFree(b, i, x.X.Place.Local)
							if free == nil {
								return nil
							}
							o.shell[s], o.shell[free], moved = true, true, true
						}
					}
				case *mir.Call:
					for i, a := range s.Args {
						if a.Kind == mir.OpMove && len(a.Place.Proj) == 0 && o.in[a.Place.Local] {
							k := fr.keeps[fr.p.BySym[s.Sym]]
							if moved || box || s.Sym == "" || s.Detached || i >= len(k) || k[i] {
								return nil
							}
							o.calls[s], moved = true, true
						}
					}
				case *mir.Forget:
					// Without the free before it, somebody else has the block now.
					if o.in[s.Local] && !(box && i > 0 && o.shell[b.Stmts[i-1]]) {
						return nil
					}
				case *mir.Hold:
					for _, a := range s.Args {
						if a.Kind != mir.OpConst && o.in[a.Place.Local] {
							return nil
						}
					}
				}
				flow.Stmt(s, func(p mir.Place, a flow.Acc, _ *mir.Operand) {
					if !o.in[p.Local] {
						return
					}
					if len(p.Proj) > 0 {
						ok = ok && box && p.Proj[0].Kind == mir.ProjDeref
						return
					}
					switch a {
					case flow.Move:
						ok = ok && moved
					case flow.Write:
						as, isAssign := s.(*mir.Assign)
						ok = ok && isAssign && (as == def || moved)
					case flow.Read, flow.BorrowMut:
						ok = false
					}
				})
			}
			flow.Term(b.Term, func(p mir.Place, _ flow.Acc, _ *mir.Operand) {
				ok = ok && !(o.in[p.Local] && len(p.Proj) == 0)
			})
		}
		if !ok {
			return nil
		}
	}
	return o
}

// shellFree is the mem_free that follows `q = move b as rawptr` at b.Stmts[i],
// with the Forget of b next to it.
func shellFree(b *mir.Block, i int, box mir.LocalID) mir.Stmt {
	if i+2 >= len(b.Stmts) {
		return nil
	}
	q := b.Stmts[i].(*mir.Assign).Dst
	_, free := intrinsicOf(b.Stmts[i+1], hir.MemFree)
	fg, ok := b.Stmts[i+2].(*mir.Forget)
	if !ok || fg.Local != box || free == nil || len(q.Proj) != 0 || len(free.Args) != 2 || !isWhole(free.Args[0], q.Local) || !oneBlock(free.Args[1]) {
		return nil
	}
	return b.Stmts[i+1]
}

// freeBefore reports whether no local can own the block when it is allocated.
func (o *owners) freeBefore(f *mir.Func, alloc *mir.Assign) bool {
	g := flow.NewGraph(f)
	in := map[*mir.Block]map[mir.LocalID]bool{}
	ok := true
	step := func(b *mir.Block) map[mir.LocalID]bool {
		has := map[mir.LocalID]bool{}
		for l := range in[b] {
			has[l] = true
		}
		for _, s := range b.Stmts {
			if s == mir.Stmt(alloc) && len(has) > 0 {
				ok = false
			}
			flow.Stmt(s, func(p mir.Place, a flow.Acc, _ *mir.Operand) {
				if !o.in[p.Local] || len(p.Proj) > 0 {
					return
				}
				switch a {
				case flow.Write:
					has[p.Local] = true
				case flow.Move, flow.Drop, flow.Dead:
					delete(has, p.Local)
				}
			})
		}
		return has
	}
	for changed := true; changed; {
		changed = false
		for _, b := range g.Order {
			for l := range step(b) {
				for _, s := range mir.Succs(b.Term) {
					if in[s] == nil {
						in[s] = map[mir.LocalID]bool{}
					}
					if !in[s][l] {
						in[s][l], changed = true, true
					}
				}
			}
		}
	}
	return ok
}

// place gives s storage in the frame, and ends it where the block was freed.
func (fr *framer) place(f *mir.Func, s site, o *owners) {
	u, pos := fr.p.U, s.alloc.Pos
	store := f.NewLocal("", s.elem, pos)
	ref := f.NewLocal("", u.RefMut(s.elem), pos)
	dead := &mir.StorageDead{Local: store, Pos: pos}
	for _, b := range f.Blocks {
		out := make([]mir.Stmt, 0, len(b.Stmts)+2)
		for _, st := range b.Stmts {
			switch d := st.(type) {
			case *mir.Assign:
				switch {
				case d == s.alloc:
					out = append(out,
						&mir.Assign{Dst: mir.L(ref), Pos: pos, X: &mir.Ref{Place: mir.L(store), Mut: true}},
						&mir.Assign{Dst: d.Dst, Pos: pos, X: &mir.Intrinsic{Op: hir.PtrOfPlace, Type: f.Locals[d.Dst.Local].Type,
							Args: []mir.Operand{{Kind: mir.OpMove, Place: mir.L(ref), Type: f.Locals[ref].Type}}}})
					continue
				case d == s.owner:
					if v, ok := d.X.(*mir.FuncVal); ok {
						n := *v
						n.EnvDrop = fr.dropOnly(v.EnvDrop, s.elem)
						st = &mir.Assign{Dst: d.Dst, X: &n, Pos: d.Pos}
					}
				case o.shell[st]:
					continue
				}
			case *mir.Forget:
				if o.in[d.Local] {
					out = append(out, st, dead)
					continue
				}
			case *mir.Call:
				if o.calls[st] {
					out = append(out, st, dead)
					continue
				}
			case *mir.Drop:
				if !o.in[d.Place.Local] || len(d.Place.Proj) > 0 {
					break
				}
				if f.Locals[d.Place.Local].Type.Kind == types.Box {
					// The content only: there is no block to free.
					if s.elem.NeedsDrop() {
						out = append(out, &mir.Drop{Pos: d.Pos, Place: d.Place.With(mir.Proj{Kind: mir.ProjDeref, Type: s.elem})})
					}
				} else {
					out = append(out, st)
				}
				out = append(out, dead)
				continue
			}
			out = append(out, st)
		}
		b.Stmts = out
	}
}

// dropOnly is the function that drops the captures as sym does, but doesn't
// free the environment; or "" if there is nothing to drop.
func (fr *framer) dropOnly(sym string, env *types.Type) string {
	if !env.NeedsDrop() {
		return ""
	}
	name := sym + "$frame"
	if fr.p.BySym[name] != nil {
		return name
	}
	old := fr.p.BySym[sym]
	f := *old
	f.Sym = name
	f.Blocks = nil
	made := map[*mir.Block]*mir.Block{}
	for _, b := range old.Blocks {
		made[b] = f.NewBlock()
	}
	for _, b := range old.Blocks {
		n := made[b]
		n.Loop = b.Loop
		for _, s := range b.Stmts {
			if _, free := intrinsicOf(s, hir.MemFree); free == nil {
				n.Stmts = append(n.Stmts, s)
			}
		}
		switch t := b.Term.(type) {
		case *mir.Return:
			n.Term = t
		case *mir.Goto:
			n.Term = &mir.Goto{To: made[t.To]}
		case *mir.If:
			n.Term = &mir.If{Cond: t.Cond, Then: made[t.Then], Else: made[t.Else], Likely: t.Likely}
		default:
			panic("opt: unexpected end of a block in an envdrop")
		}
	}
	fr.p.Funcs = append(fr.p.Funcs, &f)
	fr.p.BySym[name] = &f
	return name
}

// frameSize is the size of a t in bytes, or a little more.
func frameSize(t *types.Type) int64 {
	word := func(n int64) int64 { return (n + 7) &^ 7 }
	sum := func(ts []*types.Type) (n int64) {
		for _, t := range ts {
			s := frameSize(t)
			if s >= 8 {
				n = word(n)
			}
			n += s
		}
		return n
	}
	switch t.Kind {
	case types.Void, types.Never:
		return 0
	case types.Bool:
		return 1
	case types.String, types.List, types.Func:
		return 24
	case types.Box, types.RawPtr:
		return 8
	case types.Ref:
		return 16
	case types.Array:
		n := frameSize(t.Elem)
		if n > 0 && t.Len > maxFrameBytes/n {
			return maxFrameBytes + 1
		}
		return n * t.Len
	case types.Tuple:
		return word(sum(t.Elems))
	}
	if t.IsNumber() {
		return int64(t.Bits()+7) / 8
	}
	if t.Named == nil {
		return maxFrameBytes + 1
	}
	if t.Named.Iface {
		return 16
	}
	var n int64
	for _, f := range t.Named.Fields {
		n = sum([]*types.Type{f.Type}) + word(n)
	}
	for _, v := range t.Named.Variants {
		n = max(n, 8+word(sum(v.Types)))
	}
	return word(n)
}

// recursive finds the functions that may be entered again while they run. A
// call of a func value or an interface method may reach every function that is
// used as one.
func recursive(p *mir.Program) map[*mir.Func]bool {
	unknown := &mir.Func{} // whatever an indirect call reaches
	calls := map[*mir.Func][]*mir.Func{}
	edge := func(f *mir.Func, sym string) {
		if g := p.BySym[sym]; g != nil && !g.Extern {
			calls[f] = append(calls[f], g)
		}
	}
	for _, v := range p.VTables {
		for _, m := range v.Methods {
			edge(unknown, m)
		}
	}
	for _, f := range p.Funcs {
		for _, b := range f.Blocks {
			for _, s := range b.Stmts {
				switch s := s.(type) {
				case *mir.Call:
					if s.Sym == "" {
						calls[f] = append(calls[f], unknown)
					} else {
						edge(f, s.Sym)
					}
				case *mir.Assign:
					if v, ok := s.X.(*mir.FuncVal); ok {
						edge(unknown, v.Sym)
					}
				}
			}
		}
	}
	// Tarjan's strongly connected components.
	index, low := map[*mir.Func]int{}, map[*mir.Func]int{}
	onStack, out := map[*mir.Func]bool{}, map[*mir.Func]bool{}
	var stack []*mir.Func
	var visit func(f *mir.Func)
	visit = func(f *mir.Func) {
		index[f] = len(index) + 1
		low[f] = index[f]
		stack = append(stack, f)
		onStack[f] = true
		for _, g := range calls[f] {
			if g == f {
				out[f] = true
			}
			if index[g] == 0 {
				visit(g)
				low[f] = min(low[f], low[g])
			} else if onStack[g] {
				low[f] = min(low[f], index[g])
			}
		}
		if low[f] != index[f] {
			return
		}
		for i := len(stack) - 1; ; i-- {
			g := stack[i]
			onStack[g] = false
			if g != f {
				out[g], out[f] = true, true
			}
			if g == f {
				stack = stack[:i]
				return
			}
		}
	}
	for _, f := range p.Funcs {
		if index[f] == 0 {
			visit(f)
		}
	}
	return out
}
