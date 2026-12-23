package ownership

import (
	"go/token"
	"go/types"
	"slices"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/flow"
)

// Typed reuse asks about storage that itself holds references: a record, or a
// slice of pointers. The deep trace follows what is loaded from it as if it
// were the storage, so keeping a child of a record reads as keeping the record.
//
// The rule loaded_value_is_not_the_storage tells them apart. Walk again and
// follow a load only if it may read a local variable that holds a reference to
// the storage. If the walk then finds no reference stored anywhere else, no
// other memory holds one, so the loads that it left out cannot yield one. A fact
// that only the full walk finds is therefore about another object, which the
// rewrite does not touch: it assigns every field anew. The exception is a slice
// field whose array the rewrite keeps (FieldArrays).
//
// The stores are a condition of their own (StoredInside), because the trace
// takes a store into memory that it follows, as in r.next = r, for an access.

// holdsReferences reports whether the storage v refers to can hold references.
func holdsReferences(v ssa.Value) bool {
	if v == nil {
		return false
	}
	switch t := v.Type().Underlying().(type) {
	case *types.Pointer:
		return !PointerFree(t.Elem())
	case *types.Slice:
		return !PointerFree(t.Elem())
	}
	return false
}

// loadsContent reports a use that reads what the storage behind the reference v
// holds, one value or all elements at once, and keeps nothing of v itself.
func loadsContent(v ssa.Value, u flow.Use) bool {
	if l, ok := u.Instr.(*ssa.UnOp); ok {
		return l.Op == token.MUL && l.X == v && !maybeVariable(v, map[ssa.Value]bool{})
	}
	return movesElements(v, u.Instr)
}

// maybeVariable reports whether the address v may be that of a local variable
// that holds a reference to the storage, so that loading from v yields the
// reference itself. Such a variable holds one reference and nothing else
// (HeldInAggregate is a fact), so it is no struct or array, and no field or
// element of one.
func maybeVariable(v ssa.Value, seen map[ssa.Value]bool) bool {
	if p, ok := v.Type().Underlying().(*types.Pointer); ok && aggregate(p.Elem()) {
		return false
	}
	switch x := v.(type) {
	case *ssa.FieldAddr, *ssa.IndexAddr:
		return false
	case *ssa.Const:
		return !x.IsNil()
	case *ssa.Phi:
		if seen[x] {
			return false
		}
		seen[x] = true
		for _, e := range x.Edges {
			if maybeVariable(e, seen) {
				return true
			}
		}
		return false
	}
	return true
}

// aggregate reports a type whose values can hold a reference among others.
func aggregate(t types.Type) bool {
	switch t.Underlying().(type) {
	case *types.Struct, *types.Array, *types.Tuple:
		return true
	}
	return false
}

// movesElements reports a builtin that reads, writes or zeroes the elements of
// the slice v and keeps nothing of v itself: append(x, v...), copy with v on
// either side, and clear(v).
func movesElements(v ssa.Value, ins ssa.Instruction) bool {
	c, ok := ins.(*ssa.Call)
	if !ok || !isSlice(v.Type()) {
		return false
	}
	switch args := c.Call.Args; builtin(&c.Call) {
	case "append":
		return len(args) == 2 && args[1] == v && args[0] != v
	case "copy", "clear":
		return slices.Contains(args, v)
	}
	return false
}

// storedInside lists the stores that put one of refs into memory other than a
// local variable the walk follows, and that known has no fact about, and every
// struct or array among refs.
func (s *Set) storedInside(f *Facts, refs map[ssa.Value]bool, known []Fact) []Fact {
	at := map[ssa.Instruction]bool{}
	for _, x := range known {
		at[x.Instr] = true
	}
	var out []Fact
	for _, v := range flow.SortedValues(refs) {
		if aggregate(v.Type()) {
			ins, ok := v.(ssa.Instruction)
			if !ok {
				ins = f.instr
			}
			out = append(out, Fact{
				Code: HeldInAggregate, Source: SourceTrace, Instr: ins, Value: v, Position: s.Near(ins),
				Detail: "a struct or an array may hold a reference to the storage",
			})
		}
		for _, u := range s.g.Uses[v] {
			st, ok := u.Instr.(*ssa.Store)
			if !ok || st.Val != v || at[st] {
				continue
			}
			if slot, ok := st.Addr.(*ssa.Alloc); ok && slot != f.value && refs[slot] {
				continue
			}
			at[st] = true
			out = append(out, Fact{
				Code: StoredInside, Source: SourceTrace, Instr: st, Value: v, Position: s.Near(st),
				Detail: "a reference to the storage is stored in memory that is reached through it",
			})
		}
	}
	return out
}

// strayStores is the same question for storage that holds no references. No
// reference to it can be stored inside it, so every store of one must go to a
// local variable that the walk follows, by name or through a merge of nothing but
// such names. The answer does not depend on what the trace takes for internal.
func (s *Set) strayStores(traces ...*flow.Trace) []*ssa.Store {
	var out []*ssa.Store
	for _, tr := range traces {
		for _, v := range flow.SortedValues(tr.Values) {
			if !flow.CarriesStorage(v.Type()) {
				continue
			}
			for _, u := range s.g.Uses[v] {
				st, ok := u.Instr.(*ssa.Store)
				if !ok || st.Val != v {
					continue
				}
				if !variables(tr, st.Addr, map[ssa.Value]bool{}) {
					out = append(out, st)
				}
			}
		}
	}
	return out
}

// variables reports whether addr is the address of a local variable that tr
// follows, whichever way it was reached.
func variables(tr *flow.Trace, addr ssa.Value, seen map[ssa.Value]bool) bool {
	switch x := addr.(type) {
	case *ssa.Alloc:
		_, followed := tr.Values[x]
		return followed
	case *ssa.Const:
		return x.IsNil()
	case *ssa.Phi:
		if seen[x] {
			return true // being shown
		}
		seen[x] = true
		return !slices.ContainsFunc(x.Edges, func(e ssa.Value) bool { return !variables(tr, e, seen) })
	}
	return false
}

// aboutLoadedValue: the reference that the fact's instruction uses is one that
// the storage held, not one to the storage, or the instruction only moves or
// zeroes elements.
func aboutLoadedValue(_ *Set, f *Facts, fact Fact, _ Operation) bool {
	if f.refs == nil {
		return false
	}
	if fact.Value != nil {
		return !f.refs[fact.Value] || movesElements(fact.Value, fact.Instr)
	}
	for _, op := range fact.Instr.Operands(nil) {
		if *op != nil && f.refs[*op] {
			return false
		}
	}
	return true
}

// FieldDecision answers for the array of one slice field of a record.
type FieldDecision struct {
	Field string
	*Decision
}

// FieldArrays decides, for each slice field of the record f is about, whether
// the next iteration may use the field's array again in place. That is an
// operation of its own: there the loaded value does refer to storage that the
// rewrite reuses. The program may only read the field from the record, and
// nothing may keep the array or a part of it. The answer is about the array; the
// record may be reused either way, with the field set anew. Unless this Set has
// authorised reusing the record, every field declines.
func (s *Set) FieldArrays(f *Facts) []FieldDecision {
	if f.refs == nil {
		return nil
	}
	ptr, ok := f.value.Type().Underlying().(*types.Pointer)
	if !ok {
		return nil
	}
	rec, ok := ptr.Elem().Underlying().(*types.Struct)
	if !ok {
		return nil
	}
	starts := make([]map[ssa.Value][]string, rec.NumFields())
	facts := make([][]Fact, rec.NumFields())
	add := func(i int, code, detail string, ins ssa.Instruction, v ssa.Value) {
		facts[i] = append(facts[i], Fact{Code: code, Source: SourceTrace, Instr: ins, Value: v, Position: s.Near(ins), Detail: detail})
	}
	for _, v := range flow.SortedValues(f.refs) {
		if !types.Identical(v.Type(), f.value.Type()) {
			continue
		}
		for _, u := range s.g.Uses[v] {
			// Under another type the same fields are other fields, which the
			// loop below would not see.
			if to, ok := u.Instr.(ssa.Value); ok && retypes(u.Instr) && !types.Identical(to.Type(), v.Type()) {
				for i := range facts {
					add(i, FieldNotOnlyRead, "the record's pointer is converted to another type", u.Instr, v)
				}
			}
			if l, ok := u.Instr.(*ssa.UnOp); ok && l.Op == token.MUL {
				for i := range facts {
					add(i, HeldInAggregate, "the whole record is copied, with this slice", l, v)
				}
			}
			fa, ok := u.Instr.(*ssa.FieldAddr)
			if !ok {
				continue
			}
			for _, w := range s.g.Uses[fa] {
				switch x := w.Instr.(type) {
				case *ssa.DebugRef:
				case *ssa.UnOp:
					if starts[fa.Field] == nil {
						starts[fa.Field] = map[ssa.Value][]string{}
					}
					starts[fa.Field][x] = []string{"field"}
				default:
					add(fa.Field, FieldNotOnlyRead, "the program sets the field or takes its address, so the array may be another object's", x, fa)
				}
			}
		}
	}
	// The array lives as long as the record that holds it, so its loop is the
	// record's: that question is settled by the decision about the record.
	own := Obligation{Name: NotLoopCarried, Proof: "record_reused"}
	if !s.reused[f.instr] {
		own.Blockers = []Blocker{{Name: RecordNotReused, Source: SourceID, Detail: "no decision of this analysis authorises reusing the record"}}
	}
	var out []FieldDecision
	for i := range facts {
		if _, ok := rec.Field(i).Type().Underlying().(*types.Slice); !ok {
			continue
		}
		name := rec.Field(i).Name()
		of := &Facts{id: f.id, set: s, instr: f.instr, fn: f.fn, facts: append(facts[i], s.keptBy(starts[i])...)}
		op := Operation{Strategy: Typed, Name: "keep-field-array:" + name, At: f.instr}
		out = append(out, FieldDecision{name, s.Decide(of, op, own)})
	}
	return out
}

// retypes reports an instruction whose result is its operand under a type of
// its own. Boxing is a fact about the record itself, which only a decoder that
// fills the fields discharges.
func retypes(ins ssa.Instruction) bool {
	switch ins.(type) {
	case *ssa.ChangeType, *ssa.Convert, *ssa.MultiConvert:
		return true
	}
	return false
}

// keptBy walks from starts, without what is loaded from the storage they refer
// to, and lists what keeps a reference or could not be followed.
func (s *Set) keptBy(starts map[ssa.Value][]string) []Fact {
	if len(starts) == 0 {
		return nil
	}
	tr := s.g.TraceCut(nil, starts, flow.DeepMode, loadsContent)
	var out []Fact
	add := func(code, detail string, ins ssa.Instruction, v ssa.Value) {
		out = append(out, Fact{Code: code, Source: SourceTrace, Instr: ins, Value: v, Position: s.Near(ins), Detail: detail})
	}
	for _, b := range tr.Blockers {
		add(b.Code, b.Detail, b.Instr, b.Value)
	}
	for _, r := range tr.Returns {
		add(Returned, "", r.Instr, r.Value)
	}
	for _, c := range tr.Captures {
		add(Captured, "", c.Instr, c.Binding)
	}
	for _, sp := range tr.Spawns {
		add(Spawned, "", sp.Instr, sp.Value)
	}
	for _, c := range tr.Contracts {
		add(ExternalContract, "", c.Instr, nil)
	}
	for _, v := range flow.SortedValues(tr.Values) {
		for _, u := range s.g.Uses[v] {
			st, ok := u.Instr.(*ssa.Store)
			if ok && st.Val == v && !slices.ContainsFunc(out, func(x Fact) bool { return x.Instr == st }) {
				add(StoredInside, "a reference to the array is stored", st, v)
			}
		}
	}
	return out
}
