// Package flow holds the control-flow and dataflow helpers that packages own
// and opt share: which places a statement touches and how, predecessors,
// liveness and bitsets.
package flow

import (
	"github.com/anicoll/alloy/lang/ast"
	"github.com/anicoll/alloy/lang/mir"
)

// Acc says how a statement touches a place.
type Acc int

const (
	Read      Acc = iota // copy, Discr, Len, index operand
	Move                 // read and leave uninitialised
	Borrow               // shared Ref or Window
	BorrowMut            // exclusive Ref or Window
	Write                // destination of Assign or Call
	Drop                 // Drop statement
	Dead                 // StorageDead
)

// Visitor receives each access. op is the operand it came from, or nil.
type Visitor func(p mir.Place, a Acc, op *mir.Operand)

func place(p mir.Place, a Acc, op *mir.Operand, f Visitor) {
	for i := range p.Proj {
		if p.Proj[i].Kind == mir.ProjIndex {
			Operand(&p.Proj[i].Idx, f)
		}
	}
	f(p, a, op)
}

// Operand visits one operand.
func Operand(o *mir.Operand, f Visitor) {
	switch o.Kind {
	case mir.OpCopy:
		place(o.Place, Read, o, f)
	case mir.OpMove:
		place(o.Place, Move, o, f)
	}
}

// RvalueOperands calls g with a pointer to each operand of x and returns x,
// which is a fresh value if it had to be rebuilt.
func RvalueOperands(x mir.Rvalue, g func(*mir.Operand)) mir.Rvalue {
	switch r := x.(type) {
	case *mir.Use:
		g(&r.X)
	case *mir.Unary:
		g(&r.X)
	case *mir.Binary:
		g(&r.X)
		g(&r.Y)
	case *mir.Cast:
		g(&r.X)
	case *mir.Window:
		g(&r.Lo)
		g(&r.Hi)
	case *mir.Aggregate:
		for i := range r.Elems {
			g(&r.Elems[i])
		}
	case *mir.FuncVal:
		g(&r.Env)
	case *mir.Intrinsic:
		for i := range r.Args {
			g(&r.Args[i])
		}
	}
	return x
}

func rvalue(x mir.Rvalue, f Visitor) {
	switch r := x.(type) {
	case *mir.Ref:
		place(r.Place, borrowAcc(r.Mut), nil, f)
		return
	case *mir.Window:
		place(r.Place, borrowAcc(r.Mut), nil, f)
	case *mir.Discr:
		place(r.Place, Read, nil, f)
		return
	case *mir.Len:
		place(r.Place, Read, nil, f)
		return
	}
	RvalueOperands(x, func(o *mir.Operand) { Operand(o, f) })
}

func borrowAcc(mut bool) Acc {
	if mut {
		return BorrowMut
	}
	return Borrow
}

// Stmt visits the accesses of s in evaluation order. Forget, Hold and Keep
// touch no storage.
func Stmt(s mir.Stmt, f Visitor) {
	switch s := s.(type) {
	case *mir.Assign:
		rvalue(s.X, f)
		place(s.Dst, Write, nil, f)
	case *mir.Call:
		if s.Ptr != nil {
			Operand(s.Ptr, f)
		}
		for i := range s.Args {
			Operand(&s.Args[i], f)
		}
		place(s.Dst, Write, nil, f)
	case *mir.Drop:
		place(s.Place, Drop, nil, f)
	case *mir.StorageDead:
		f(mir.L(s.Local), Dead, nil)
	case *mir.BoundsCheck:
		Operand(&s.Idx, f)
		Operand(&s.Len, f)
	case *mir.NonZero:
		Operand(&s.X, f)
	}
}

// Term visits the operands of a terminator.
func Term(t mir.Term, f Visitor) {
	switch t := t.(type) {
	case *mir.If:
		Operand(&t.Cond, f)
	case *mir.Switch:
		Operand(&t.X, f)
	case *mir.Panic:
		Operand(&t.Msg, f)
	}
}

// Pos is the source position of s, or the zero Pos.
func Pos(s mir.Stmt) ast.Pos {
	switch s := s.(type) {
	case *mir.Assign:
		return s.Pos
	case *mir.Call:
		return s.Pos
	case *mir.Drop:
		return s.Pos
	case *mir.StorageDead:
		return s.Pos
	case *mir.BoundsCheck:
		return s.Pos
	case *mir.NonZero:
		return s.Pos
	case *mir.Hold:
		return s.Pos
	}
	return ast.Pos{}
}

// Graph is the reachable part of a function in reverse postorder.
type Graph struct {
	Order []*mir.Block
	Preds map[*mir.Block][]*mir.Block // only for lookups: never range over it
}

func NewGraph(f *mir.Func) *Graph {
	g := &Graph{Preds: map[*mir.Block][]*mir.Block{}}
	if len(f.Blocks) == 0 {
		return g
	}
	seen := map[*mir.Block]bool{}
	type frame struct {
		b     *mir.Block
		succs []*mir.Block
	}
	var post []*mir.Block
	stack := []frame{{f.Blocks[0], mir.Succs(f.Blocks[0].Term)}}
	seen[f.Blocks[0]] = true
	for len(stack) > 0 {
		top := &stack[len(stack)-1]
		if len(top.succs) == 0 {
			post = append(post, top.b)
			stack = stack[:len(stack)-1]
			continue
		}
		s := top.succs[len(top.succs)-1]
		top.succs = top.succs[:len(top.succs)-1]
		g.Preds[s] = append(g.Preds[s], top.b)
		if !seen[s] {
			seen[s] = true
			stack = append(stack, frame{s, mir.Succs(s.Term)})
		}
	}
	for i := len(post) - 1; i >= 0; i-- {
		g.Order = append(g.Order, post[i])
	}
	return g
}

// Bits is a fixed-size bit set.
type Bits []uint64

func NewBits(n int) Bits      { return make(Bits, (n+63)/64) }
func (b Bits) Has(i int) bool { return b[i/64]&(1<<(i%64)) != 0 }
func (b Bits) Set(i int)      { b[i/64] |= 1 << (i % 64) }
func (b Bits) Clear(i int)    { b[i/64] &^= 1 << (i % 64) }
func (b Bits) Clone() Bits    { return append(Bits(nil), b...) }

// Or adds o to b and reports whether b grew.
func (b Bits) Or(o Bits) bool {
	grew := false
	for i, w := range o {
		if w&^b[i] != 0 {
			b[i] |= w
			grew = true
		}
	}
	return grew
}

func (b Bits) Empty() bool {
	for _, w := range b {
		if w != 0 {
			return false
		}
	}
	return true
}

// Each calls f for every member in increasing order.
func (b Bits) Each(f func(int)) {
	for i, w := range b {
		for j := 0; w != 0; j, w = j+1, w>>1 {
			if w&1 != 0 {
				f(i*64 + j)
			}
		}
	}
}
