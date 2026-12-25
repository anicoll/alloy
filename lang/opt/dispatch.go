package opt

import (
	"slices"

	"github.com/anicoll/alloy/lang/mir"
	"github.com/anicoll/alloy/lang/own/flow"
)

// dispatch gives each arm of an interpreter's switch its own copy of the way
// back to it. In
//
//	for { op := code[pc]; pc++; match op { .. } }
//
// all arms jump to one place, which checks pc, loads op and jumps through the
// table: the processor sees one jump for all instructions, which it predicts
// worse than one for each. LLVM copies such a block into the arms by itself, but
// not if a check of pc or the test of a loop's condition is part of it. So the
// arms get all but the switch here, and LLVM does the rest where it pays. (A
// switch in each arm was slower: the loop had no header any more.)
//
// Every path runs the statements it ran before in the same order, so nothing
// has to be proven.
func dispatch(f *mir.Func) {
	for _, h := range flow.NewGraph(f).Order {
		if h.Loop {
			if g := flow.NewGraph(f); len(g.Preds[h]) > 0 {
				(&dispatcher{f: f, g: g, h: h}).run()
			}
		}
	}
}

const (
	minDispatchArms  = 6
	maxDispatchHead  = 16   // statements
	maxDispatchAdded = 1000 // statements
	maxJoin          = 3    // statements
)

type dispatcher struct {
	f    *mir.Func
	g    *flow.Graph
	h    *mir.Block
	head []*mir.Block // h and what follows it, up to the block with the switch
}

// back is an edge from an arm back to the head, with the statements of the
// blocks between them that only join arms.
type back struct {
	from, to *mir.Block
	between  []mir.Stmt
}

func (d *dispatcher) run() {
	l := naturalLoop(d.g, d.h)
	if l == nil || !d.findHead(l) {
		return
	}
	var edges []back
	d.edges(l, d.h, nil, &edges)
	size := 0
	for _, b := range d.head {
		size += len(b.Stmts)
	}
	if len(edges) < minDispatchArms || size > maxDispatchHead || size*len(edges) > maxDispatchAdded {
		return
	}

	last := d.head[len(d.head)-1]
	jump := &mir.Block{Term: last.Term, Loop: true}

	// Locals used only in the head get a name for each copy: codegen knows more
	// about a local that is set once.
	inHead, outside := map[mir.LocalID]bool{}, map[mir.LocalID]bool{}
	var order []mir.LocalID
	for i := 0; i <= d.f.NParams; i++ {
		outside[mir.LocalID(i)] = true
	}
	for _, b := range d.head {
		mentioned(b, func(x mir.LocalID) {
			if !inHead[x] {
				inHead[x] = true
				order = append(order, x)
			}
		})
	}
	mentioned(jump, func(x mir.LocalID) { outside[x] = true })
	for _, b := range d.f.Blocks {
		if !slices.Contains(d.head, b) {
			mentioned(b, func(x mir.LocalID) { outside[x] = true })
		}
	}
	for _, b := range d.head {
		for _, s := range b.Stmts {
			a, ok := s.(*mir.Assign)
			if !ok || !outside[a.Dst.Local] {
				continue
			}
			// Of a borrow that is set once codegen looks up what it is of: for a
			// list or a string always, for the function's own locals if the borrow
			// becomes a raw pointer.
			if r, ok := a.X.(*mir.Ref); ok && (isList(d.f.PlaceType(r.Place)) ||
				!slices.ContainsFunc(r.Place.Proj, func(j mir.Proj) bool { return j.Kind == mir.ProjDeref })) {
				return
			}
		}
	}

	d.f.Blocks = append(d.f.Blocks, jump)
	last.Term = &mir.Goto{To: jump}
	d.h.Loop = false
	for _, e := range edges {
		mine := map[mir.LocalID]mir.LocalID{}
		for _, x := range order {
			if !outside[x] {
				o := d.f.Locals[x]
				mine[x] = d.f.NewLocal(o.Name, o.Type, o.Pos)
			}
		}
		ren := renamer{local: func(x mir.LocalID) mir.LocalID {
			if n, ok := mine[x]; ok {
				return n
			}
			return x
		}}
		twin := map[*mir.Block]*mir.Block{}
		for _, b := range d.head {
			twin[b] = d.f.NewBlock()
		}
		for _, s := range e.between {
			first := twin[d.h]
			first.Stmts = append(first.Stmts, copyStmt(s, renamer{local: func(x mir.LocalID) mir.LocalID { return x }}))
		}
		for _, b := range d.head {
			t := twin[b]
			for _, s := range b.Stmts {
				t.Stmts = append(t.Stmts, copyStmt(s, ren))
			}
			t.Term = copyTerm(b.Term, ren, func(b *mir.Block) *mir.Block {
				if n := twin[b]; n != nil {
					return n
				}
				return b
			})
		}
		e.from.Term = copyTerm(e.from.Term, renamer{local: func(x mir.LocalID) mir.LocalID { return x }}, func(b *mir.Block) *mir.Block {
			if b == e.to {
				return twin[d.h]
			}
			return b
		})
	}
	live := map[*mir.Block]bool{}
	for _, b := range flow.NewGraph(d.f).Order {
		live[b] = true
	}
	d.f.Blocks = slices.DeleteFunc(d.f.Blocks, func(b *mir.Block) bool { return !live[b] })
	for i, b := range d.f.Blocks {
		b.ID = i
	}
}

// findHead follows the loop from its header to a switch with enough arms. False
// if there is none, or nothing in front of it that would stop LLVM.
func (d *dispatcher) findHead(l *loopInfo) bool {
	stops := false
	for b := d.h; len(d.head) < 4; {
		d.head = append(d.head, b)
		var next *mir.Block
		switch t := b.Term.(type) {
		case *mir.Goto:
			next = t.To
		case *mir.If:
			if l.in[t.Then] == l.in[t.Else] {
				return false
			}
			next, stops = t.Then, true
			if !l.in[next] {
				next = t.Else
			}
		case *mir.Switch:
			for _, s := range b.Stmts {
				switch s.(type) {
				case *mir.BoundsCheck, *mir.NonZero:
					stops = true
				}
			}
			return stops && d.worthIt(l, t) && d.copyable(b.Stmts)
		default:
			return false
		}
		if !l.in[next] || next == d.h || len(d.g.Preds[next]) != 1 || !d.copyable(b.Stmts) {
			return false
		}
		b = next
	}
	return false
}

// worthIt: enough arms go back to the switch, and most of them do something
// that can't become a choice between numbers without a jump.
func (d *dispatcher) worthIt(l *loopInfo, t *mir.Switch) bool {
	seen := map[*mir.Block]bool{}
	arms, work := 0, 0
	for _, b := range t.To {
		if seen[b] || !l.in[b] {
			continue
		}
		seen[b] = true
		arms++
		if slices.ContainsFunc(b.Stmts, func(s mir.Stmt) bool {
			switch s := s.(type) {
			case *mir.Call, *mir.BoundsCheck, *mir.Drop:
				return true
			case *mir.Assign:
				return len(s.Dst.Proj) > 0
			}
			return false
		}) {
			work++
		}
	}
	return arms >= minDispatchArms && 2*work >= arms
}

func (d *dispatcher) copyable(stmts []mir.Stmt) bool {
	return !slices.ContainsFunc(stmts, func(s mir.Stmt) bool {
		switch s := s.(type) {
		case *mir.BoundsCheck, *mir.NonZero, *mir.StorageDead, *mir.Forget, *mir.Keep:
			return false
		case *mir.Assign:
			switch r := s.X.(type) {
			case *mir.Use, *mir.Unary, *mir.Binary, *mir.Cast, *mir.Ref, *mir.Len, *mir.Discr:
				return false
			case *mir.Intrinsic:
				return !pureOp(r.Op)
			}
		}
		return true
	})
}

// edges lists the edges to b from inside the loop, and instead of one from a
// block that only joins arms the edges to that.
func (d *dispatcher) edges(l *loopInfo, b *mir.Block, between []mir.Stmt, out *[]back) {
	seen := map[*mir.Block]bool{}
	for _, p := range d.g.Preds[b] {
		if !l.in[p] || seen[p] {
			continue
		}
		seen[p] = true
		if len(between)+len(p.Stmts) <= maxJoin && d.joins(p, 0) {
			d.edges(l, p, append(slices.Clone(p.Stmts), between...), out)
			continue
		}
		*out = append(*out, back{p, b, between})
	}
}

// joins: b does little but bring arms together, itself or after another such
// block. Two are more likely the end of an if, which may need no jump at all.
func (d *dispatcher) joins(b *mir.Block, depth int) bool {
	if _, ok := b.Term.(*mir.Goto); !ok || depth > 3 || len(b.Stmts) > maxJoin || b.Loop || slices.Contains(d.head, b) || !d.copyable(b.Stmts) {
		return false
	}
	return len(d.g.Preds[b]) >= 3 || slices.ContainsFunc(d.g.Preds[b], func(p *mir.Block) bool { return d.joins(p, depth+1) })
}
