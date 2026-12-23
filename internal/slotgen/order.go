package slotgen

import (
	"fmt"
	"go/ast"
	"go/token"
	gotypes "go/types"
	"slices"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/ownership"
)

// This file settles old_value_dead: once a rewritten store may have run, no
// value that shares storage with an earlier value of any slot of the container
// is used again (issue #171).
//
// The question is asked of values, not of readers. ownership.OldValues lists
// everything that may share such storage, in every function. A value is in
// danger where it is live across a program point that can run the store: the
// rewrite's own statements, a call that may lead to them, or the deferred calls
// of a return. calls.go decides where a call may lead.

// maxOrderQueries bounds the uses compared with program points for one store.
const maxOrderQueries = 200000

type orderCheck struct {
	set    *ownership.Set
	calls  *callGraph
	stores []ssa.Instruction

	values   []ssa.Value
	fromSlot map[ssa.Value]bool
	// storedBy lists, for a stored allocation, the stores that put it in a slot.
	// Until one of them has run it is not an old value.
	storedBy map[ssa.Value][]ssa.Instruction

	budget int
	seen   map[string]bool
	open   []ownership.Blocker
}

// run is a program point that can run one of the stores.
type run struct {
	ins  ssa.Instruction
	code string
	what string
}

// oldValues returns what keeps old_value_dead open for the container that all
// of stores write to. The answer is for the container, not for one store: every
// one of them may be rewritten.
func oldValues(set *ownership.Set, calls *callGraph, stores []ssa.Instruction) []ownership.Blocker {
	o := &orderCheck{set: set, calls: calls, stores: stores, storedBy: map[ssa.Value][]ssa.Instruction{}, budget: maxOrderQueries, seen: map[string]bool{}}
	var allocs []ssa.Value
	for _, st := range stores {
		if a, ok := ownership.Stored(st).(ssa.Value); ok {
			allocs = append(allocs, a)
			o.storedBy[a] = append(o.storedBy[a], st)
		}
	}
	var facts []ownership.Fact
	o.values, o.fromSlot, facts = set.OldValues(stores[0], allocs)
	// A value that could not be followed may be used at any time.
	for _, f := range facts {
		o.block(f.Code, f.Position, "an old value cannot be followed further")
	}
	at := set.Near(stores[0])
	if why := set.CallersNotLoaded(stores[0]); why != "" {
		o.block(ownership.CallersNotAnalysed, at, why)
	}
	if where := o.concurrent(); where != "" {
		o.block(ConcurrentAccess, where, "a function started here may replace a slot or hold a slot value on another goroutine")
	}
	may := make([]*reach, len(stores))
	for i, st := range stores {
		may[i] = calls.reaching(st.Parent())
	}
	runs := map[*ssa.Function][]run{}
	for _, v := range o.values {
		fn := v.Parent()
		if fn == nil || v.Referrers() == nil {
			continue
		}
		rs, ok := runs[fn]
		if !ok {
			rs = o.runs(fn, may)
			runs[fn] = rs
		}
		o.value(fn, v, rs)
		if o.budget < 0 {
			o.block("analysis_limit_exceeded", at, "too many uses of old values to order")
			break
		}
	}
	return o.open
}

func (o *orderCheck) block(code, pos, detail string, evidence ...string) {
	if !o.seen[code+pos] {
		o.seen[code+pos] = true
		o.open = append(o.open, ownership.Blocker{Name: code, Source: "slotgen.order", Position: pos, Detail: detail, Evidence: evidence})
	}
}

func (o *orderCheck) late(r run, v ssa.Value, use ssa.Instruction, how string) {
	pos, at := o.set.Near(use), o.set.Near(r.ins)
	got := pos
	if d, ok := v.(ssa.Instruction); ok {
		got = o.set.Near(d)
	}
	o.block(r.code, pos, fmt.Sprintf("the value obtained at %s is used at %s %s %s at %s", got, pos, how, r.what, at), got, at)
}

// value reports the uses of v, in fn, that may come after one of rs.
func (o *orderCheck) value(fn *ssa.Function, v ssa.Value, rs []run) {
	if a, ok := v.(*ssa.Alloc); ok && flow.TypeHasPointer(a.Type().Underlying().(*gotypes.Pointer).Elem()) {
		o.cell(a, rs)
		return
	}
	stored, own := o.storedBy[base(v)]
	for _, r := range rs {
		if own && !slices.ContainsFunc(stored, func(st ssa.Instruction) bool { return passes(st, base(v), r.ins, r.ins.Block()) }) {
			continue
		}
		for _, use := range *v.Referrers() {
			if o.budget--; o.budget < 0 {
				return
			}
			if headerOnly(v, use) {
				continue
			}
			switch {
			case slices.ContainsFunc(useBlocks(v, use), func(b *ssa.BasicBlock) bool { return passes(r.ins, v, use, b) }):
				o.late(r, v, use, "after")
			case r.ins != use && delayed(use) && passes(use, nil, r.ins, r.ins.Block()) && sameStatement(fn, r.ins, use):
				// go/ssa evaluates operands from left to right. The compiler
				// may read memory after a call that stands further right in
				// the same statement, and the language allows it.
				o.late(r, v, use, "in the same statement as")
			}
		}
	}
}

// runs lists the points of fn that can run one of the stores.
func (o *orderCheck) runs(fn *ssa.Function, may []*reach) []run {
	var out []run
	call := func(ins ssa.Instruction, c *ssa.CallCommon, what string) {
		code := ""
		for _, m := range may {
			if x := m.code(o.calls.target(c)); x == SurvivingReader || code == "" {
				code = x
			}
		}
		if code != "" {
			out = append(out, run{ins, code, what})
		}
	}
	// The rewrite writes to the old storage where the new value was allocated,
	// before the store.
	replaces := map[ssa.Instruction]bool{}
	for _, st := range o.stores {
		replaces[st], replaces[ownership.Stored(st)] = true, true
	}
	for _, b := range fn.Blocks {
		for _, ins := range b.Instrs {
			switch x := ins.(type) {
			case *ssa.Call:
				call(x, x.Common(), "a call that may replace it,")
			case *ssa.RunDefers:
				for _, d := range deferred(fn) {
					call(x, d.Common(), "a deferred call that may replace it,")
				}
			}
			if replaces[ins] {
				out = append(out, run{ins, SurvivingReader, "it is replaced"})
			}
		}
	}
	return out
}

// cell checks a local variable that holds old values: what a store put in
// before a run is not read after it. Later stores are not taken into account. If
// the variable's address is more than loaded from and stored through, there may
// be stores that are not in the list, at any time.
func (o *orderCheck) cell(a *ssa.Alloc, rs []run) {
	for _, r := range rs {
		for _, in := range *a.Referrers() {
			switch x := in.(type) {
			case *ssa.DebugRef, *ssa.UnOp:
				continue
			case *ssa.Store:
				if !passes(x, nil, r.ins, r.ins.Block()) {
					continue
				}
			}
			for _, use := range *a.Referrers() {
				if _, dbg := use.(*ssa.DebugRef); dbg {
					continue
				}
				if _, st := in.(*ssa.Store); st && use == in {
					continue
				}
				if s, ok := use.(*ssa.Store); ok && s.Addr == ssa.Value(a) {
					continue
				}
				if slices.ContainsFunc(useBlocks(a, use), func(b *ssa.BasicBlock) bool { return passes(r.ins, nil, use, b) }) {
					o.late(r, a, use, "after")
				}
			}
		}
	}
}

// concurrent returns where a function starts that may run on another goroutine
// and replace a slot or hold a value of one, or "".
func (o *orderCheck) concurrent() string {
	spawned := o.calls.spawned()
	for _, st := range o.stores {
		if at := spawned[st.Parent()]; at != "" {
			return at
		}
	}
	for _, v := range o.values {
		if o.fromSlot[v] {
			if at := spawned[v.Parent()]; at != "" {
				return at
			}
		}
	}
	return ""
}

func deferred(fn *ssa.Function) []*ssa.Defer {
	var out []*ssa.Defer
	for _, b := range fn.Blocks {
		for _, ins := range b.Instrs {
			if d, ok := ins.(*ssa.Defer); ok {
				out = append(out, d)
			}
		}
	}
	return out
}

// base is the value that v is a part of, within one function.
func base(v ssa.Value) ssa.Value {
	for {
		switch x := v.(type) {
		case *ssa.Slice:
			v = x.X
		case *ssa.IndexAddr:
			v = x.X
		case *ssa.ChangeType:
			v = x.X
		case *ssa.SliceToArrayPointer:
			v = x.X
		default:
			return v
		}
	}
}

// headerOnly reports a use of v that does not depend on its storage: its length
// or a comparison with nil.
func headerOnly(v ssa.Value, use ssa.Instruction) bool {
	switch x := use.(type) {
	case *ssa.DebugRef:
		return true
	case *ssa.Call:
		return builtinName(&x.Call) == "len"
	case *ssa.BinOp:
		other := x.X
		if other == v {
			other = x.Y
		}
		c, ok := other.(*ssa.Const)
		return ok && c.IsNil() && (x.Op == token.EQL || x.Op == token.NEQ)
	}
	return false
}

// delayed reports a use that the language does not order against function calls
// in the same statement: anything but a call of a function.
func delayed(use ssa.Instruction) bool {
	c, ok := use.(*ssa.Call)
	return !ok || builtinName(&c.Call) != ""
}

// useBlocks are the blocks at the end of which, or in which, use reads v. A phi
// reads its operand where control leaves the predecessor.
func useBlocks(v ssa.Value, use ssa.Instruction) []*ssa.BasicBlock {
	phi, ok := use.(*ssa.Phi)
	if !ok {
		return []*ssa.BasicBlock{use.Block()}
	}
	var out []*ssa.BasicBlock
	for i, e := range phi.Edges {
		if e == v {
			out = append(out, phi.Block().Preds[i])
		}
	}
	return out
}

// passes reports whether control can go from the instruction from to use, which
// happens in block at, without running the definition of def again. A def of
// nil, a parameter or a captured variable is never run again.
//
// def dominates use, so a path from a point that def does not dominate always
// runs def first.
func passes(from ssa.Instruction, def ssa.Value, use ssa.Instruction, at *ssa.BasicBlock) bool {
	d, _ := def.(ssa.Instruction)
	fb := from.Block()
	fi, ui, di := instrIndex(fb, from), len(at.Instrs), -1
	if use.Block() == at {
		if _, phi := use.(*ssa.Phi); !phi {
			ui = instrIndex(at, use)
		}
	}
	var cut *ssa.BasicBlock
	if d != nil {
		cut = d.Block()
		if cut == fb {
			if di = instrIndex(fb, d); di >= fi {
				return false
			}
		}
	}
	if fb == at && fi < ui {
		return true
	}
	return reachableFrom(fb, cut)[at]
}

// sameStatement reports whether two instructions of fn come from one statement,
// not counting statements nested in it.
func sameStatement(fn *ssa.Function, a, b ssa.Instruction) bool {
	pa, pb := positionOf(a), positionOf(b)
	if fn.Syntax() == nil || !pa.IsValid() || !pb.IsValid() {
		return a.Block() == b.Block()
	}
	return statementAt(fn.Syntax(), pa) == statementAt(fn.Syntax(), pb)
}

func positionOf(ins ssa.Instruction) token.Pos {
	if ins.Pos().IsValid() {
		return ins.Pos()
	}
	for _, op := range ins.Operands(nil) {
		if d, ok := (*op).(ssa.Instruction); ok && d.Pos().IsValid() {
			return d.Pos()
		}
	}
	return token.NoPos
}

func statementAt(root ast.Node, pos token.Pos) ast.Stmt {
	var found ast.Stmt
	ast.Inspect(root, func(n ast.Node) bool {
		if n == nil || pos < n.Pos() || n.End() <= pos {
			return false
		}
		if s, ok := n.(ast.Stmt); ok {
			found = s
		}
		return true
	})
	return found
}
