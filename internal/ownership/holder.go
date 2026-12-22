package ownership

import (
	"fmt"
	"go/token"
	"go/types"
	"slices"
	"strings"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/flow"
)

// The holder trace answers, for a slot container (an array of slices in a
// struct field or a package variable), who can still reach a value that a
// store takes out of it.
//
// It does not look for known ways out. It accepts four uses of the container's
// memory and reports every other one:
//
//   - &c.slots is indexed, or overwritten with an empty container;
//   - &c.slots[i] is loaded from or stored through;
//   - a container, or a struct that holds it, is moved by value only while its
//     slots are provably nil;
//   - a loaded slot value goes where the deep flow trace can follow it, and
//     that trace finds no escape.
//
// Memory is identified by the struct type and field, so the trace also reports
// whatever lets the same memory go by another type, and any code that can
// touch it and is not analysed.
type holderTrace struct {
	s      *Set
	pkg    *types.Package
	global *ssa.Global // a package-level array, or
	owner  string      // the key of the struct type that has the field
	ownerT types.Type
	field  int
	holdsT map[types.Type]bool
	facts  *Facts
	starts map[ssa.Value][]string
}

// Holder returns the facts about the container that a slot store writes to.
func (s *Set) Holder(store ssa.Instruction) *Facts {
	h := &holderTrace{s: s, holdsT: map[types.Type]bool{}, starts: map[ssa.Value][]string{}, facts: &Facts{set: s, values: map[ssa.Value]bool{}, holder: true}}
	st, ok := store.(*ssa.Store)
	if !ok || !h.identify(st) {
		h.add(HolderNotIdentified, store, nil)
		return h.facts
	}
	key := h.key()
	h.facts.container = key
	if f := s.holders[key]; f != nil {
		return f
	}
	h.trace()
	s.holders[key] = h.facts
	return h.facts
}

// OldValues lists every value that may share storage with something the
// container of store holds or held: what is loaded from a slot, and allocs, the
// allocations that are stored into one, with all their aliases. fromSlot are
// the ones a load leads to. The addresses of the container and of its slots are
// not among them. open is what the trace could not follow; with any, the list
// is not complete.
func (s *Set) OldValues(store ssa.Instruction, allocs []ssa.Value) (values []ssa.Value, fromSlot map[ssa.Value]bool, open []Fact) {
	holder := s.Holder(store)
	starts, addresses := map[ssa.Value][]string{}, map[ssa.Value]bool{}
	for v := range holder.starts {
		starts[v], addresses[v] = []string{"holder"}, true
		for _, u := range s.g.Uses[v] { // a package variable has no Referrers
			if ia, ok := u.Instr.(*ssa.IndexAddr); ok && ia.X == v {
				starts[ia], addresses[ia] = []string{"slot"}, true
			}
		}
	}
	fromSlot = map[ssa.Value]bool{}
	slots := s.g.TraceCut(nil, starts, flow.DeepMode, copied)
	for v := range slots.Values {
		fromSlot[v] = true
	}
	for _, v := range allocs {
		starts[v] = []string{"alloc"}
	}
	tr := s.g.TraceCut(nil, starts, flow.DeepMode, copied)
	h := &holderTrace{s: s, facts: &Facts{facts: slices.Clip(holder.facts)}}
	h.escapes(slots)
	h.escapes(tr)
	for _, v := range flow.SortedValues(tr.Values) {
		if addresses[v] {
			continue
		}
		values = append(values, v)
	}
	return values, fromSlot, h.facts.facts
}

// key names the container h identified.
func (h *holderTrace) key() string {
	if h.global != nil {
		return "var " + h.global.RelString(nil)
	}
	return h.owner + "." + fmt.Sprint(h.field)
}

func (h *holderTrace) identify(st *ssa.Store) bool {
	ia, ok := st.Addr.(*ssa.IndexAddr)
	if !ok {
		return false
	}
	switch x := ia.X.(type) {
	case *ssa.Global:
		h.global, h.pkg = x, x.Pkg.Pkg
		return true
	case *ssa.FieldAddr:
		t := types.Unalias(pointee(x.X.Type()))
		h.owner, h.ownerT, h.field, h.pkg = TypeKey(t), t, x.Field, pkgOf(st.Parent())
		if n, ok := t.(*types.Named); ok && n.Obj().Pkg() != nil {
			h.pkg = n.Obj().Pkg()
		}
		return h.pkg != nil
	}
	return false
}

// declared is where the container is declared.
func (h *holderTrace) declared() string {
	pos := token.NoPos
	if h.global != nil {
		pos = h.global.Pos()
	} else if st, ok := h.ownerT.Underlying().(*types.Struct); ok {
		pos = st.Field(h.field).Pos()
	}
	return h.s.g.Prog.SSA.Fset.Position(pos).String()
}

func pkgOf(fn *ssa.Function) *types.Package {
	for fn.Parent() != nil {
		fn = fn.Parent()
	}
	if o := fn.Origin(); o != nil {
		fn = o
	}
	if fn.Pkg == nil {
		return nil
	}
	return fn.Pkg.Pkg
}

func (h *holderTrace) add(code string, ins ssa.Instruction, v ssa.Value) {
	h.fact(code, "", ins, v)
}

func (h *holderTrace) fact(code, detail string, ins ssa.Instruction, v ssa.Value) {
	h.put(Fact{Code: code, Source: SourceHolder, Instr: ins, Value: v, Position: h.s.Near(ins), Detail: detail})
}

// Near is the position of ins, or of an operand or its function when it has
// none: loads and wrappers often do not. It is "" when nothing has one.
func (s *Set) Near(ins ssa.Instruction) string {
	if ins == nil {
		return ""
	}
	if p := s.g.Position(ins); p != "" {
		return p
	}
	if p := s.g.Prog.SSA.Fset.Position(near(ins)); p.IsValid() {
		return p.String()
	}
	return ""
}

func (h *holderTrace) put(f Fact) {
	for _, x := range h.facts.facts {
		if x.key() == f.key() {
			return
		}
	}
	h.facts.facts = append(h.facts.facts, f)
}

func near(ins ssa.Instruction) token.Pos {
	for _, op := range ins.Operands(nil) {
		if *op != nil && (*op).Pos().IsValid() {
			return (*op).Pos()
		}
	}
	return ins.Parent().Pos()
}

func (h *holderTrace) trace() {
	w := h.s.theWorld()
	touches := map[*ssa.Function]bool{}
	for _, fn := range w.fns {
		if h.scan(fn, w.analysed[fn]) {
			touches[fn] = true
		}
	}
	for _, fn := range w.generic {
		h.scan(fn, false)
	}
	// The order and concurrency questions are answered over the analysed
	// functions, so one outside them must not lead to the container either.
	for _, fn := range w.fns {
		if !w.analysed[fn] && reaches(fn, touches, map[*ssa.Function]bool{}) {
			h.put(Fact{Code: AccessorNotAnalysed, Source: SourceHolder, Position: h.s.g.Prog.SSA.Fset.Position(fn.Pos()).String(), Detail: fn.String() + " is not called by analysed code"})
		}
	}
	if why := h.openTo(); why != "" {
		h.put(Fact{Code: AccessorNotAnalysed, Source: SourceHolder, Position: h.declared(), Detail: why})
	}
	if w.linked != "" {
		h.put(Fact{Code: HolderReflect, Source: SourceHolder, Position: w.linkedAt, Detail: "a second name for memory or code: " + w.linked})
	}
	if w.open != "" {
		h.put(Fact{Code: MethodsNotEnumerated, Source: SourceHolder, Position: h.declared(), Detail: w.open})
	}
	h.facts.starts = h.starts
	tr := h.s.g.TraceCut(nil, h.starts, flow.DeepMode, copied)
	h.escapes(tr)
}

// escapes reports whatever keeps a value the trace could not follow.
func (h *holderTrace) escapes(tr *flow.Trace) {
	for _, b := range tr.Blockers {
		h.fact(b.Code, b.Detail, b.Instr, b.Value)
	}
	for _, r := range tr.Returns {
		h.add(Returned, r.Instr, r.Value)
	}
	for _, c := range tr.Captures {
		h.add(Captured, c.Instr, c.Binding)
	}
	for _, sp := range tr.Spawns {
		h.add(Spawned, sp.Instr, sp.Value)
	}
	for _, c := range tr.Contracts {
		h.add(ExternalContract, c.Instr, nil)
	}
}

func reaches(fn *ssa.Function, target, seen map[*ssa.Function]bool) bool {
	if fn == nil || seen[fn] {
		return false
	}
	if target[fn] {
		return true
	}
	seen[fn] = true
	for _, x := range referenced(fn) {
		if reaches(x, target, seen) {
			return true
		}
	}
	return false
}

// scan checks every instruction of fn against the accepted uses. It reports
// whether fn touches the container.
func (h *holderTrace) scan(fn *ssa.Function, analysed bool) bool {
	touched := false
	report := func(code string, ins ssa.Instruction, v ssa.Value) {
		touched = true
		h.add(code, ins, v)
	}
	for _, p := range fn.Params {
		if h.holds(p.Type()) && !unread(p) {
			report(HolderCopied, first(fn), p)
		}
	}
	for _, b := range fn.Blocks {
		for _, ins := range b.Instrs {
			for _, op := range ins.Operands(nil) {
				if *op == nil {
					continue
				}
				// A global is its own address; it has no defining instruction.
				if g, ok := (*op).(*ssa.Global); ok && h.isGlobal(g) {
					touched = true
					h.address(ins, g, analysed, report)
				}
				if f := FuncValue(*op); f != nil && f.Blocks == nil && h.about(f) {
					report(AccessorNotAnalysed, ins, *op)
				}
			}
			switch x := ins.(type) {
			case *ssa.FieldAddr:
				if h.isContainer(x) {
					touched = true
					for _, r := range *x.Referrers() {
						h.address(r, x, analysed, report)
					}
				}
			case *ssa.MakeInterface:
				if h.leadsTo(x.X.Type(), map[types.Type]bool{}) && !OnlyKeptAlive(x) {
					report(HolderReflect, ins, x.X)
				}
			case *ssa.ChangeType:
				if h.retypes(x.X.Type(), x.Type()) {
					report(HolderConverted, ins, x.X)
				}
			case *ssa.MultiConvert:
				if h.retypes(x.X.Type(), x.Type()) {
					report(HolderConverted, ins, x.X)
				}
			case *ssa.Convert:
				// Pointer arithmetic can reach the container from any
				// address, so no use of unsafe.Pointer is followed.
				if isUnsafe(x.X.Type()) || isUnsafe(x.Type()) {
					h.add(HolderReflect, ins, x.X)
				} else if h.retypes(x.X.Type(), x.Type()) {
					report(HolderConverted, ins, x.X)
				}
			case *ssa.Call:
				switch builtin(&x.Call) {
				case "append", "copy":
					// These two copy elements without a value of their type.
					if sl, ok := x.Call.Args[0].Type().Underlying().(*types.Slice); ok && h.holds(sl.Elem()) {
						report(HolderCopied, ins, x)
					}
				case "Add", "Slice", "SliceData", "String", "StringData":
					// The functions of package unsafe. Like a conversion, they
					// can lead from any address to the container next to it.
					h.add(HolderReflect, ins, x)
				}
			}
			if v, ok := ins.(ssa.Value); ok && h.holds(v.Type()) && !unread(v) && !h.empty(v, map[ssa.Value]bool{}) {
				report(HolderCopied, ins, v)
			}
		}
	}
	return touched
}

// address checks one use of the container's address.
func (h *holderTrace) address(use ssa.Instruction, addr ssa.Value, analysed bool, report func(string, ssa.Instruction, ssa.Value)) {
	if analysed {
		h.starts[addr] = []string{"holder"}
	} else {
		report(AccessorNotAnalysed, use, addr)
	}
	switch x := use.(type) {
	case *ssa.DebugRef:
		return
	case *ssa.IndexAddr:
		if x.X != addr {
			break
		}
		for _, r := range *x.Referrers() {
			switch y := r.(type) {
			case *ssa.DebugRef:
				continue
			case *ssa.UnOp:
				if y.Op == token.MUL {
					continue
				}
			case *ssa.Store:
				if y.Addr == ssa.Value(x) && y.Val != ssa.Value(x) {
					continue
				}
			}
			report(HolderPublished, r, x)
		}
		return
	case *ssa.Store:
		if x.Addr == addr {
			if !h.empty(x.Val, map[ssa.Value]bool{}) {
				report(HolderCopied, use, x.Val)
			}
			return
		}
	case *ssa.UnOp:
		if x.Op == token.MUL {
			if !unread(x) {
				report(HolderCopied, use, x)
			}
			return
		}
	}
	report(HolderPublished, use, addr)
}

// isGlobal compares by name: a package and its test variant each have their own
// copy of a variable.
func (h *holderTrace) isGlobal(g *ssa.Global) bool {
	return h.global != nil && g.Name() == h.global.Name() && g.Pkg.Pkg.Path() == h.pkg.Path()
}

func (h *holderTrace) isContainer(fa *ssa.FieldAddr) bool {
	return h.global == nil && fa.Field == h.field && h.owns(pointee(fa.X.Type()))
}

// owns reports the struct type that has the container. In a generic body the
// type arguments are open, so every instance of its type may be meant.
func (h *holderTrace) owns(t types.Type) bool {
	if TypeKey(t) == h.owner {
		return true
	}
	n, ok := types.Unalias(t).(*types.Named)
	o, owner := h.ownerT.(*types.Named)
	return ok && owner && o.TypeArgs().Len() > 0 && flow.Parameterised(n) && TypeKey(n.Origin()) == TypeKey(o.Origin())
}

// holds reports whether a value of type t has the container inside it, so
// that moving the value moves the slot headers.
func (h *holderTrace) holds(t types.Type) bool {
	if h.global != nil || t == nil {
		return false
	}
	if r, ok := h.holdsT[t]; ok {
		return r
	}
	h.holdsT[t] = false
	r := false
	switch u := t.Underlying().(type) {
	case *types.Struct:
		r = h.owns(t)
		for f := range u.Fields() {
			r = r || h.holds(f.Type())
		}
	case *types.Array:
		r = h.holds(u.Elem())
	case *types.Tuple:
		for v := range u.Variables() {
			r = r || h.holds(v.Type())
		}
	}
	h.holdsT[t] = r
	return r
}

// retypes reports a conversion after which memory that holds the container is
// addressed as another type.
func (h *holderTrace) retypes(from, to types.Type) bool {
	f, t := pointee(from), pointee(to)
	return (h.holds(f) || h.holds(t)) && TypeKey(f) != TypeKey(t)
}

// about reports whether a function without a body handles the container's
// type. Only an instance of another package's generic function can: anything
// else would have to name the type, and then its package is a user of it.
func (h *holderTrace) about(fn *ssa.Function) bool {
	for _, t := range fn.TypeArgs() {
		if h.leadsTo(t, map[types.Type]bool{}) {
			return true
		}
	}
	return h.leadsTo(fn.Signature, map[types.Type]bool{}) || fn.Signature.Recv() != nil && h.leadsTo(fn.Signature.Recv().Type(), map[types.Type]bool{})
}

func (h *holderTrace) leadsTo(t types.Type, seen map[types.Type]bool) bool {
	if t == nil || seen[t] {
		return false
	}
	seen[t] = true
	if h.holds(t) {
		return true
	}
	if n, ok := types.Unalias(t).(*types.Named); ok {
		for a := range n.TypeArgs().Types() {
			if h.leadsTo(a, seen) {
				return true
			}
		}
	}
	switch u := t.Underlying().(type) {
	case *types.Pointer:
		return h.leadsTo(u.Elem(), seen)
	case *types.Slice:
		return h.leadsTo(u.Elem(), seen)
	case *types.Array:
		return h.leadsTo(u.Elem(), seen)
	case *types.Chan:
		return h.leadsTo(u.Elem(), seen)
	case *types.Map:
		return h.leadsTo(u.Key(), seen) || h.leadsTo(u.Elem(), seen)
	case *types.Signature:
		return h.leadsTo(u.Params(), seen) || h.leadsTo(u.Results(), seen)
	case *types.Tuple:
		for v := range u.Variables() {
			if h.leadsTo(v.Type(), seen) {
				return true
			}
		}
	case *types.Struct:
		for f := range u.Fields() {
			if h.leadsTo(f.Type(), seen) {
				return true
			}
		}
	}
	return false
}

// empty reports whether v is proved to hold no slot value, so that a copy of
// v shares nothing: zero values, literals that set no slot, and functions that
// return them. Whatever it does not know is not empty.
func (h *holderTrace) empty(v ssa.Value, seen map[ssa.Value]bool) bool {
	if seen[v] {
		return true
	}
	seen[v] = true
	switch x := v.(type) {
	case *ssa.Const:
		return true
	case *ssa.UnOp:
		al, ok := x.X.(*ssa.Alloc)
		return ok && x.Op == token.MUL && h.emptyCell(al, seen)
	case *ssa.Phi:
		for _, e := range x.Edges {
			if !h.empty(e, seen) {
				return false
			}
		}
		return true
	case *ssa.ChangeType:
		return h.empty(x.X, seen)
	case *ssa.Field:
		return h.empty(x.X, seen)
	case *ssa.Extract:
		c, ok := x.Tuple.(*ssa.Call)
		return ok && h.emptyResult(c, x.Index, seen)
	case *ssa.Call:
		return h.emptyResult(x, 0, seen)
	}
	return false
}

func (h *holderTrace) emptyResult(c *ssa.Call, index int, seen map[ssa.Value]bool) bool {
	fn := c.Call.StaticCallee()
	if fn == nil || fn.Blocks == nil || fn.Recover != nil {
		return false
	}
	for _, b := range fn.Blocks {
		if r, ok := b.Instrs[len(b.Instrs)-1].(*ssa.Return); ok && !h.empty(r.Results[index], seen) {
			return false
		}
	}
	return true
}

// emptyCell reports whether it is proved that nothing puts a slot value into
// the memory at addr: it is only read, or filled with empty values. Memory
// that has no array of slices in it cannot hold one, so a field of such a type
// may be used in any way; the container may have been built in a field of any
// other struct, so every other field counts, whatever type it belongs to.
func (h *holderTrace) emptyCell(addr ssa.Value, seen map[ssa.Value]bool) bool {
	refs := addr.Referrers()
	if refs == nil {
		return false
	}
	for _, r := range *refs {
		switch x := r.(type) {
		case *ssa.DebugRef:
		case *ssa.UnOp:
			if x.Op != token.MUL {
				return false
			}
		case *ssa.Store:
			if x.Addr != addr || !h.empty(x.Val, seen) {
				return false
			}
		case *ssa.FieldAddr:
			switch {
			case h.isContainer(x):
				for _, y := range *x.Referrers() {
					st, ok := y.(*ssa.Store)
					if _, dbg := y.(*ssa.DebugRef); dbg {
						continue
					}
					if !ok || st.Addr != ssa.Value(x) || !h.empty(st.Val, seen) {
						return false
					}
				}
			case !hasSlots(pointee(x.Type()), map[types.Type]bool{}):
			case !h.emptyCell(x, seen):
				return false
			}
		case *ssa.IndexAddr:
			// An element either holds arrays of slices itself, or is a slot of
			// an array on its way into the container.
			if hasSlots(pointee(x.Type()), map[types.Type]bool{}) {
				if !h.emptyCell(x, seen) {
					return false
				}
			} else if !nilSlot(x) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// hasSlots reports whether a value of type t has, inside it, an array with
// slices in its elements. A type parameter may stand for one.
func hasSlots(t types.Type, seen map[types.Type]bool) bool {
	t = types.Unalias(t)
	if _, ok := t.(*types.TypeParam); ok {
		return true
	}
	if seen[t] {
		return false
	}
	seen[t] = true
	switch u := t.Underlying().(type) {
	case *types.Array:
		return hasSlice(u.Elem())
	case *types.Struct:
		for f := range u.Fields() {
			if hasSlots(f.Type(), seen) {
				return true
			}
		}
	}
	return false
}

func hasSlice(t types.Type) bool {
	t = types.Unalias(t)
	if _, ok := t.(*types.TypeParam); ok {
		return true
	}
	switch u := t.Underlying().(type) {
	case *types.Slice:
		return true
	case *types.Array:
		return hasSlice(u.Elem())
	case *types.Struct:
		for f := range u.Fields() {
			if hasSlice(f.Type()) {
				return true
			}
		}
	}
	return false
}

// nilSlot reports whether a slot is only read, or set to nil.
func nilSlot(slot *ssa.IndexAddr) bool {
	for _, r := range *slot.Referrers() {
		switch x := r.(type) {
		case *ssa.DebugRef:
		case *ssa.UnOp:
			if x.Op != token.MUL {
				return false
			}
		case *ssa.Store:
			if c, ok := x.Val.(*ssa.Const); !ok || !c.IsNil() || x.Addr != ssa.Value(slot) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// unread reports a value nothing looks at, such as the array that
// `for i := range c.slots` evaluates.
func unread(v ssa.Value) bool {
	refs := v.Referrers()
	if refs == nil {
		return false
	}
	for _, r := range *refs {
		if c, ok := r.(*ssa.Call); ok && builtin(&c.Call) == "len" {
			continue
		}
		if _, ok := r.(*ssa.DebugRef); !ok {
			return false
		}
	}
	return true
}

// OnlyKeptAlive reports an interface value that only runtime.KeepAlive gets;
// it does not read its argument.
func OnlyKeptAlive(mi *ssa.MakeInterface) bool {
	kept := false
	for _, r := range *mi.Referrers() {
		if _, ok := r.(*ssa.DebugRef); ok {
			continue
		}
		c, ok := r.(*ssa.Call)
		if !ok || c.Call.StaticCallee() == nil || c.Call.StaticCallee().String() != "runtime.KeepAlive" {
			return false
		}
		kept = true
	}
	return kept
}

func first(fn *ssa.Function) ssa.Instruction { return fn.Blocks[0].Instrs[0] }

func pointee(t types.Type) types.Type {
	if p, ok := t.Underlying().(*types.Pointer); ok {
		return p.Elem()
	}
	return t
}

func isUnsafe(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Kind() == types.UnsafePointer
}

// TypeKey names a type so that every spelling of it, through any alias and in
// any build variant of its package, gives the same key. Types declared in
// different functions under one name share a key, which only merges them.
func TypeKey(t types.Type) string {
	switch t := types.Unalias(t).(type) {
	case *types.Named:
		var b strings.Builder
		if p := t.Obj().Pkg(); p != nil {
			b.WriteString(p.Path() + ".")
		}
		b.WriteString(t.Obj().Name())
		for i := range t.TypeArgs().Len() {
			b.WriteString(map[bool]string{true: "[", false: ","}[i == 0] + TypeKey(t.TypeArgs().At(i)))
		}
		if t.TypeArgs().Len() > 0 {
			b.WriteString("]")
		}
		return b.String()
	case *types.Pointer:
		return "*" + TypeKey(t.Elem())
	case *types.Slice:
		return "[]" + TypeKey(t.Elem())
	case *types.Array:
		return fmt.Sprintf("[%d]%s", t.Len(), TypeKey(t.Elem()))
	case *types.Map:
		return "map[" + TypeKey(t.Key()) + "]" + TypeKey(t.Elem())
	case *types.Struct:
		var fs []string
		for f := range t.Fields() {
			name := f.Name() + " "
			if f.Embedded() {
				name = ""
			}
			fs = append(fs, name+TypeKey(f.Type()))
		}
		return "struct{" + strings.Join(fs, "; ") + "}"
	case *types.Chan:
		return fmt.Sprintf("chan%d %s", t.Dir(), TypeKey(t.Elem()))
	case *types.Tuple:
		var vs []string
		for v := range t.Variables() {
			vs = append(vs, TypeKey(v.Type()))
		}
		return "(" + strings.Join(vs, ", ") + ")"
	case *types.Signature:
		return fmt.Sprintf("func%s%v%s", TypeKey(t.Params()), t.Variadic(), TypeKey(t.Results()))
	case *types.Interface:
		var ms []string
		for m := range t.Methods() { // sorted by name
			ms = append(ms, m.Id()+TypeKey(m.Type()))
		}
		return "interface{" + strings.Join(ms, "; ") + "}"
	default:
		return types.TypeString(t, func(p *types.Package) string { return p.Path() })
	}
}
