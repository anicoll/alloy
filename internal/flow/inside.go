package flow

import (
	"go/token"
	gotypes "go/types"

	"golang.org/x/tools/go/ssa"
)

// Trace.Values says that a value MAY be a tracked reference, or the address of
// a variable that may hold one. That is what an escape check needs, and it is
// not enough to call a store harmless: `*dst = v` keeps v in memory that the
// walk does not follow if dst is one of `&cur, &c.last`, although dst is among
// the values because of &cur (issue #171).
//
// A store is internal only if EVERY memory that its address can denote is
//
//   - the tracked storage itself, or memory reached by loading from it, or
//   - a local variable that the walk follows.
//
// denotes answers that. Whatever it does not know is a no, and so is running
// out of budget. The second half of the first rule is a promise to keep, not an
// excuse: a load can only lead somewhere if the storage holds references, and
// for such storage internal/ownership takes every store of a reference for a
// fact of its own (StoredInside).
type denotes struct {
	g      *Graph
	tr     *Trace
	budget int
	root   *frame
}

// frame is one activation that the query entered through a call, so that a
// parameter means the argument of that call. The root frame has no call: there
// a parameter means what every relevant caller passes.
type frame struct {
	call  *ssa.CallCommon
	fn    *ssa.Function
	up    *frame
	depth int
	seen  map[ssa.Value]bool // under proof: every step is a conjunction
}

const (
	denotesBudget = 4000
	denotesDepth  = 6
)

// onlyFollowed reports whether a store through addr stays in memory that the
// finished walk tr follows, or in the tracked storage.
func (g *Graph) onlyFollowed(tr *Trace, addr ssa.Value) bool {
	d := &denotes{g: g, tr: tr, budget: denotesBudget, root: &frame{seen: map[ssa.Value]bool{}}}
	return d.only(addr, d.root)
}

// exact reports a value that is by definition a reference to the tracked
// storage. What a call returned is not: it may be the argument or something
// else, so the callee is looked at.
func (d *denotes) exact(v ssa.Value) bool {
	if d.tr.Site != nil && v == d.tr.Site.Value {
		return true
	}
	if !d.tr.starts[v] {
		return false
	}
	switch x := v.(type) {
	case *ssa.Extract:
		return false
	case *ssa.Call:
		_, builtin := x.Call.Value.(*ssa.Builtin)
		return builtin
	}
	return true
}

// in is the frame in which v is to be read.
func (d *denotes) in(v ssa.Value, f *frame) *frame {
	if f.call != nil && v.Parent() != nil && v.Parent() != f.fn {
		return d.root
	}
	return f
}

// only reports whether the reference v can refer to nothing but the tracked
// storage and followed local variables. nil is fine: a store through it panics.
func (d *denotes) only(v ssa.Value, f *frame) bool {
	if d.budget--; d.budget < 0 || v == nil {
		return false
	}
	f = d.in(v, f)
	if f.seen[v] {
		return true
	}
	f.seen[v] = true
	if p, ok := v.(*ssa.Parameter); ok {
		return d.arguments(p, f, d.only)
	}
	if d.exact(v) {
		return true
	}
	switch x := v.(type) {
	case *ssa.Const:
		return x.Value == nil
	case *ssa.Alloc:
		// Only a variable that isVarSlot accepted is among the values.
		_, followed := d.tr.Values[x]
		return followed
	case *ssa.Phi:
		return d.each(x.Edges, f, d.only)
	case *ssa.FreeVar:
		return d.bindings(x, d.only)
	case *ssa.UnOp:
		// What a load yields: from the storage, memory reached through it; from
		// a variable, whatever was stored there.
		return x.Op == token.MUL && d.only(x.X, f) && d.cells(x.X, f, map[place]bool{}, func(c *ssa.Alloc, f *frame) bool {
			return d.stored(c, f, d.only)
		})
	case *ssa.Call:
		if b, ok := x.Call.Value.(*ssa.Builtin); ok {
			// The array that append may allocate has no other reference.
			return b.Name() == "append" && d.only(x.Call.Args[0], f)
		}
		return d.results(x, 0, f, d.only)
	case *ssa.Extract:
		c, ok := x.Tuple.(*ssa.Call)
		return ok && d.results(c, x.Index, f, d.only)
	}
	if x := part(v); x != nil {
		return d.only(x, f)
	}
	return false
}

// part returns the operand that v shares its memory with: v is an address in
// it, a header for it, a field of it, or the same reference under another type.
func part(v ssa.Value) ssa.Value {
	switch x := v.(type) {
	case *ssa.FieldAddr:
		return x.X
	case *ssa.IndexAddr:
		return x.X
	case *ssa.Slice:
		return x.X
	case *ssa.SliceToArrayPointer:
		return x.X
	case *ssa.ChangeType:
		return x.X
	case *ssa.Field:
		return x.X
	case *ssa.Index:
		return x.X
	}
	return nil
}

// place is a value in one activation.
type place struct {
	f *frame
	v ssa.Value
}

type visit func(ssa.Value, *frame) bool

func (d *denotes) each(vs []ssa.Value, f *frame, ok visit) bool {
	for _, v := range vs {
		if !ok(v, f) {
			return false
		}
	}
	return len(vs) > 0
}

// arguments reports whether ok accepts what p can stand for.
func (d *denotes) arguments(p *ssa.Parameter, f *frame, ok visit) bool {
	fn, idx := p.Parent(), -1
	for i, q := range fn.Params {
		if q == p {
			idx = i
		}
	}
	if f.call != nil {
		return idx >= 0 && idx < len(f.call.Args) && ok(f.call.Args[idx], f.up)
	}
	if d.exact(p) {
		return true
	}
	if d.tr.Mode != DeepMode || d.tr.entered[fn] {
		// Local: another parameter. Deep: the tracked value is made in fn or
		// returned to it, so any caller of fn counts, known or not.
		return false
	}
	// The tracked value came in through a call, so only the calls that pass one
	// matter.
	found := false
	for _, cs := range d.g.CallSites[fn] {
		if !d.passesTracked(cs) {
			continue
		}
		found = true
		if idx < 0 || idx >= len(cs.Common.Args) || !ok(cs.Common.Args[idx], d.root) {
			return false
		}
	}
	return found
}

func (d *denotes) passesTracked(cs CallSiteRef) bool {
	if _, ok := d.tr.Values[cs.Common.Value]; ok {
		return true
	}
	if _, ok := cs.Common.Value.(*ssa.MakeClosure); ok {
		return true
	}
	for _, a := range cs.Common.Args {
		if _, ok := d.tr.Values[a]; ok {
			return true
		}
	}
	return false
}

// bindings reports whether ok accepts every variable that fv can stand for.
func (d *denotes) bindings(fv *ssa.FreeVar, ok visit) bool {
	fn, idx := fv.Parent(), -1
	for i, q := range fn.FreeVars {
		if q == fv {
			idx = i
		}
	}
	mcs := d.g.closures[fn]
	for _, mc := range mcs {
		if idx < 0 || idx >= len(mc.Bindings) || !ok(mc.Bindings[idx], d.root) {
			return false
		}
	}
	return len(mcs) > 0
}

// results reports whether ok accepts everything that call c returns as result
// idx.
func (d *denotes) results(c *ssa.Call, idx int, f *frame, ok visit) bool {
	fn := calleeOf(&c.Call)
	if fn == nil || !d.g.member[fn] || len(fn.Blocks) == 0 || fn.Recover != nil || f.depth >= denotesDepth {
		return false
	}
	in := &frame{call: &c.Call, fn: fn, up: f, depth: f.depth + 1, seen: map[ssa.Value]bool{}}
	found := false
	for _, b := range fn.Blocks {
		if r, isRet := b.Instrs[len(b.Instrs)-1].(*ssa.Return); isRet {
			found = true
			if !ok(r.Results[idx], in) {
				return false
			}
		}
	}
	return found
}

// cells calls ok for every local variable that the address v may lead into. The
// tracked storage is not one. It returns false when ok does, or when v may lead
// anywhere else.
func (d *denotes) cells(v ssa.Value, f *frame, seen map[place]bool, ok func(*ssa.Alloc, *frame) bool) bool {
	if d.budget--; d.budget < 0 || v == nil {
		return false
	}
	f = d.in(v, f)
	if seen[place{f, v}] {
		return true
	}
	seen[place{f, v}] = true
	next := func(v ssa.Value, f *frame) bool { return d.cells(v, f, seen, ok) }
	if p, isParam := v.(*ssa.Parameter); isParam {
		return d.arguments(p, f, next)
	}
	if d.exact(v) {
		return true
	}
	switch x := v.(type) {
	case *ssa.Const:
		return x.Value == nil
	case *ssa.Alloc:
		return ok(x, f)
	case *ssa.Phi:
		return d.each(x.Edges, f, next)
	case *ssa.FreeVar:
		return d.bindings(x, next)
	case *ssa.UnOp:
		// An address read from memory: from the storage, it leads to more of
		// that; from a variable, to whatever was stored there.
		return x.Op == token.MUL && d.cells(x.X, f, seen, func(c *ssa.Alloc, f *frame) bool { return d.stored(c, f, next) })
	case *ssa.Call:
		if b, isBuiltin := x.Call.Value.(*ssa.Builtin); isBuiltin {
			return b.Name() == "append" && next(x.Call.Args[0], f)
		}
		return d.results(x, 0, f, next)
	case *ssa.Extract:
		c, isCall := x.Tuple.(*ssa.Call)
		return isCall && d.results(c, x.Index, f, next)
	}
	if x := part(v); x != nil {
		return next(x, f)
	}
	return false
}

// stored reports whether ok accepts every reference that the program puts into
// the local variable c. It is false if the address of c goes where stores
// through it cannot be listed.
func (d *denotes) stored(c *ssa.Alloc, f *frame, ok visit) bool {
	aliases, seen := []ssa.Value{c}, map[ssa.Value]bool{c: true}
	follow := func(v ssa.Value) {
		if !seen[v] {
			seen[v] = true
			aliases = append(aliases, v)
		}
	}
	for len(aliases) > 0 {
		a := aliases[0]
		aliases = aliases[1:]
		for _, u := range d.g.Uses[a] {
			if d.budget--; d.budget < 0 {
				return false
			}
			switch x := u.Instr.(type) {
			case *ssa.DebugRef:
			case *ssa.UnOp:
				if x.Op != token.MUL {
					return false
				}
			case *ssa.Store:
				if x.Val == a || CarriesStorage(x.Val.Type()) && !ok(x.Val, f) {
					return false
				}
			case *ssa.Phi, *ssa.FieldAddr, *ssa.IndexAddr:
				follow(x.(ssa.Value))
			case *ssa.MakeClosure:
				fn, isFunc := x.Fn.(*ssa.Function)
				if !isFunc || len(fn.Blocks) == 0 {
					return false
				}
				for i, b := range x.Bindings {
					if b == a {
						follow(fn.FreeVars[i])
					}
				}
			default:
				return false
			}
		}
	}
	return true
}

// CarriesStorage reports whether a value of type t can refer to storage. A
// string does; a number or a struct of numbers does not.
func CarriesStorage(t gotypes.Type) bool {
	switch u := t.Underlying().(type) {
	case *gotypes.Basic:
		return u.Info()&(gotypes.IsBoolean|gotypes.IsNumeric) == 0
	case *gotypes.Array:
		return CarriesStorage(u.Elem())
	case *gotypes.Struct:
		for f := range u.Fields() {
			if CarriesStorage(f.Type()) {
				return true
			}
		}
		return false
	}
	return true
}
