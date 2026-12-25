package opt

import (
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/anicoll/alloy/lang/ast"
	"github.com/anicoll/alloy/lang/hir"
	"github.com/anicoll/alloy/lang/mir"
	"github.com/anicoll/alloy/lang/own/flow"
	"github.com/anicoll/alloy/lang/types"
)

var knob = func() map[string]int {
	m := map[string]int{"size": 40, "grow": 1500, "outside": 0, "write": 1, "chain": 1, "multi": 1, "class": 2}
	for _, kv := range strings.Split(os.Getenv("INL"), ",") {
		if k, v, ok := strings.Cut(kv, "="); ok {
			m[k], _ = strconv.Atoi(v)
		}
	}
	return m
}()

type inliner struct {
	p     *mir.Program
	small map[*mir.Func]*shape // nil: not inlined
	state map[*mir.Func]int
	uses  []int // of the locals of the function being worked on
}

// shape is what inlining needs to know about a callee.
type shape struct {
	size    int
	checks  bool
	writes  bool   // stores through a borrow
	changed []bool // locals written, moved or mutably borrowed
	value   []bool // locals used other than through a deref
}

func inlineCalls(p *mir.Program) {
	in := &inliner{p: p, small: map[*mir.Func]*shape{}, state: map[*mir.Func]int{}}
	for _, f := range p.Funcs {
		in.visit(f)
	}
}

func (in *inliner) visit(f *mir.Func) {
	if in.state[f] != 0 || f.Extern || len(f.Blocks) == 0 {
		return
	}
	in.state[f] = 1
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			if c, ok := s.(*mir.Call); ok && c.Sym != "" {
				if g := in.p.BySym[c.Sym]; g != nil {
					in.visit(g)
				}
			}
		}
	}
	in.into(f)
	in.small[f] = measure(f)
}

func measure(f *mir.Func) *shape {
	s := &shape{changed: make([]bool, len(f.Locals)), value: make([]bool, len(f.Locals))}
	if f.Cold || f.Locals[0].Type.Kind == types.Never {
		return nil
	}
	ok, returns := true, 0
	visit := func(p mir.Place, a flow.Acc, _ *mir.Operand) {
		whole := len(p.Proj) == 0
		if (whole || p.Proj[0].Kind != mir.ProjDeref) && a != flow.Dead {
			s.value[p.Local] = true
		}
		switch a {
		case flow.Write, flow.BorrowMut:
			if !ownStorage(f, p) {
				s.writes = s.writes || a == flow.Write
			} else {
				s.changed[p.Local] = true
			}
		case flow.Move:
			if whole {
				s.changed[p.Local] = true
			} else {
				ok = false
			}
		case flow.Drop:
			ok = false
		}
	}
	for _, b := range f.Blocks {
		if b.Loop {
			return nil
		}
		for _, st := range b.Stmts {
			switch st := st.(type) {
			case *mir.Assign:
				switch x := st.X.(type) {
				case *mir.FuncVal:
					return nil
				case *mir.Cast:
					if x.To.Kind == types.RawPtr || x.X.Type.Kind == types.RawPtr {
						return nil
					}
				case *mir.Intrinsic:
					if !pureOp(x.Op) || x.Op == hir.NeedsDrop {
						return nil
					}
				}
				s.size++
			case *mir.BoundsCheck:
				s.checks = true
				s.size++
			case *mir.NonZero:
				s.size++
			case *mir.StorageDead, *mir.Keep, *mir.Forget:
			default:
				return nil
			}
			flow.Stmt(st, visit)
		}
		flow.Term(b.Term, visit)
		switch b.Term.(type) {
		case *mir.Return:
			returns++
		case *mir.If, *mir.Switch, *mir.Panic:
			s.size++
		}
	}
	if !ok || returns == 0 || s.size > knob["size"] || knob["multi"] == 0 && len(f.Blocks) > 1 {
		return nil
	}
	switch knob["class"] {
	case 1:
		if !s.checks {
			return nil
		}
	case 2:
		if !s.checks && !isInt64(f.Locals[0].Type) {
			return nil
		}
	}
	if s.writes {
		if knob["write"] == 0 {
			return nil
		}
		n := 0
		for _, l := range f.Locals[1 : 1+f.NParams] {
			if l.Type.HoldsBorrow() || l.Type.Kind == types.RawPtr || l.Type.Kind == types.Func {
				n++
			}
		}
		if n > 1 && knob["write"] < 2 {
			return nil
		}
	}
	return s
}

// ownStorage: p is part of its local, not of something the local points to.
func ownStorage(f *mir.Func, p mir.Place) bool {
	t := f.Locals[p.Local].Type
	for _, j := range p.Proj {
		if j.Kind == mir.ProjDeref || j.Kind == mir.ProjIndex && t.Kind != types.Array {
			return false
		}
		t = j.Type
	}
	return true
}

// leafAfter: every call f makes can be replaced, so that f may then be copied
// into a loop itself.
func (in *inliner) leafAfter(f *mir.Func) bool {
	for _, b := range f.Blocks {
		for _, s := range b.Stmts {
			if c, ok := s.(*mir.Call); ok && in.small[in.p.BySym[c.Sym]] == nil {
				return false
			}
		}
	}
	return true
}

func (in *inliner) into(f *mir.Func) {
	g := flow.NewGraph(f)
	hot := map[*mir.Block]bool{}
	loops := false
	total := 0
	for _, b := range g.Order {
		total += len(b.Stmts)
		if b.Loop {
			loops = true
			if l := naturalLoop(g, b); l != nil {
				for _, b := range l.blocks {
					hot[b] = true
				}
			}
		}
	}
	all := knob["outside"] == 1 || !f.IsClosure && !loops && knob["chain"] == 1 && total <= 2*knob["size"] && in.leafAfter(f)
	budget := knob["grow"]
	in.uses = make([]int, len(f.Locals))
	for _, b := range f.Blocks {
		mentioned(b, func(l mir.LocalID) { in.uses[l]++ })
	}
	for _, b := range g.Order {
		if !all && !hot[b] {
			continue
		}
		for cur := b; cur != nil; {
			cur = in.block(f, cur, &budget)
		}
	}
}

// block replaces the first calls in b, up to one whose body has several
// blocks. It returns the block that has what follows that one.
func (in *inliner) block(f *mir.Func, b *mir.Block, budget *int) *mir.Block {
	var out []mir.Stmt
	for i, s := range b.Stmts {
		c, ok := s.(*mir.Call)
		if !ok || c.Sym == "" {
			out = append(out, s)
			continue
		}
		g := in.p.BySym[c.Sym]
		sh := in.small[g]
		if g == nil || g == f || sh == nil || sh.size > *budget {
			out = append(out, s)
			continue
		}
		*budget -= sh.size
		if knob["v"] == 1 {
			println(f.Sym, "<-", g.Sym, sh.size)
		}
		k := &inlineCopy{in: in, f: f, g: g, call: c, sites: map[*ast.Inlined]*ast.Inlined{}}
		out = k.bind(out, sh)
		if len(g.Blocks) == 1 {
			out = append(k.stmts(out, g.Blocks[0]), k.result()...)
			continue
		}
		rest := f.NewBlock()
		rest.Stmts = append(k.result(), b.Stmts[i+1:]...)
		rest.Term = b.Term
		twin := map[*mir.Block]*mir.Block{g.Blocks[0]: b}
		for _, x := range g.Blocks[1:] {
			twin[x] = f.NewBlock()
		}
		for n, x := range g.Blocks {
			t := twin[x]
			if n == 0 {
				t.Stmts = k.stmts(out, x)
			} else {
				t.Stmts = k.stmts(nil, x)
			}
			switch y := x.Term.(type) {
			case *mir.Return:
				t.Term = &mir.Goto{To: rest}
			case *mir.Panic:
				t.Term = &mir.Panic{Msg: k.ren.operand(y.Msg), Pos: k.pos(y.Pos)}
			default:
				t.Term = copyTerm(x.Term, k.ren, func(x *mir.Block) *mir.Block { return twin[x] })
			}
		}
		return rest
	}
	b.Stmts = out
	return nil
}

// inlineCopy is one call being replaced.
type inlineCopy struct {
	in    *inliner
	f, g  *mir.Func
	call  *mir.Call
	names []mir.LocalID
	bound []bool // parameters that are the argument itself
	ren   renamer
	sites map[*ast.Inlined]*ast.Inlined
}

// pos is p as seen from f.
func (k *inlineCopy) pos(p ast.Pos) ast.Pos {
	if k.g.Pos.File == "" { // made by the compiler: no function of the program's
		return k.call.Pos
	}
	p.In = k.site(p.In)
	return p
}

func (k *inlineCopy) site(in *ast.Inlined) *ast.Inlined {
	if s := k.sites[in]; s != nil {
		return s
	}
	s := &ast.Inlined{Sym: k.g.Sym, Decl: k.g.Pos, Call: k.call.Pos}
	if in != nil {
		s = &ast.Inlined{Sym: in.Sym, Decl: in.Decl, Call: k.pos(in.Call)}
	}
	k.sites[in] = s
	return s
}

func (k *inlineCopy) bind(out []mir.Stmt, sh *shape) []mir.Stmt {
	k.names, k.bound = make([]mir.LocalID, len(k.g.Locals)), make([]bool, len(k.g.Locals))
	k.ren = renamer{local: func(l mir.LocalID) mir.LocalID { return k.names[l] }, behind: map[mir.LocalID]mir.Place{}}
	for i, l := range k.g.Locals {
		if i >= 1 && i <= k.g.NParams {
			a := k.call.Args[i-1]
			if a.Kind != mir.OpConst && len(a.Place.Proj) == 0 && !sh.value[i] && !sh.changed[i] && l.Type.Kind == types.Ref {
				if at, p := k.borrowed(out, a.Place.Local); at >= 0 {
					out = append(out[:at:at], out[at+1:]...)
					k.ren.behind[mir.LocalID(i)], k.bound[i] = p, true
					continue
				}
			}
			if a.Kind != mir.OpConst && len(a.Place.Proj) == 0 && !sh.changed[i] && a.Place.Local != 0 &&
				(l.Type.Kind == types.Ref || l.Type.IsCopy() && !sh.writes) {
				k.names[i], k.bound[i] = a.Place.Local, true
				continue
			}
		}
		k.names[i] = k.f.NewLocal(l.Name, l.Type, k.pos(l.Pos))
		if i >= 1 && i <= k.g.NParams && l.Type.Kind != types.Void {
			out = append(out, &mir.Assign{Dst: mir.L(k.names[i]), X: &mir.Use{X: k.call.Args[i-1]}, Pos: k.call.Pos})
		}
	}
	return out
}

// borrowed finds the place that t, a temporary made only for this call, is a
// borrow of, and the statement in out that made it. The place must still be the
// same one.
func (k *inlineCopy) borrowed(out []mir.Stmt, t mir.LocalID) (int, mir.Place) {
	none := mir.Place{}
	if int(t) >= len(k.in.uses) || k.in.uses[t] != 2 || int(t) <= k.f.NParams {
		return -1, none
	}
	var set []mir.LocalID // since
	for i := len(out) - 1; i >= 0; i-- {
		switch s := out[i].(type) {
		case *mir.BoundsCheck, *mir.NonZero:
		case *mir.StorageDead:
			set = append(set, s.Local)
		case *mir.Assign:
			if len(s.Dst.Proj) != 0 {
				return -1, none
			}
			if s.Dst.Local != t {
				set = append(set, s.Dst.Local)
				continue
			}
			r, ok := s.X.(*mir.Ref)
			if !ok {
				return -1, none
			}
			flow.Stmt(&mir.Drop{Place: r.Place}, func(p mir.Place, _ flow.Acc, _ *mir.Operand) {
				ok = ok && !slices.Contains(set, p.Local)
			})
			if !ok {
				return -1, none
			}
			return i, r.Place
		default:
			return -1, none
		}
	}
	return -1, none
}

func (k *inlineCopy) stmts(out []mir.Stmt, b *mir.Block) []mir.Stmt {
	for _, s := range b.Stmts {
		switch d := s.(type) {
		case *mir.StorageDead:
			if k.bound[d.Local] {
				continue
			}
		case *mir.Forget:
			if k.bound[d.Local] {
				continue
			}
		case *mir.Keep:
			continue
		}
		s = copyStmt(s, k.ren)
		switch s := s.(type) {
		case *mir.Assign:
			s.Pos = k.pos(s.Pos)
		case *mir.StorageDead:
			s.Pos = k.pos(s.Pos)
		case *mir.BoundsCheck:
			s.Pos = k.pos(s.Pos)
		case *mir.NonZero:
			s.Pos = k.pos(s.Pos)
		}
		out = append(out, s)
	}
	return out
}

// result stores what the copy returned where the call would have.
func (k *inlineCopy) result() []mir.Stmt {
	t := k.g.Locals[0].Type
	if t.Kind == types.Void {
		return nil
	}
	return []mir.Stmt{&mir.Assign{Dst: k.call.Dst, Pos: k.call.Pos,
		X: &mir.Use{X: mir.Operand{Kind: mir.OpMove, Place: mir.L(k.names[0]), Type: t}}}}
}
