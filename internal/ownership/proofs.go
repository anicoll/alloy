package ownership

import (
	"go/types"
	"slices"
	"strings"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/effects"
	"github.com/anicoll/alloy/internal/summary"
	"github.com/anicoll/alloy/internal/typedreset"
)

// Trusted assumptions a proof may rest on.
const (
	IONoRetain      = "io_no_retain"
	DecoderNoRetain = "decoder_no_retain"
)

// Proof discharges one fact for one strategy. Holds looks at the fact's own
// instruction; a strategy cannot simply assert it.
type Proof struct {
	Name       string
	Strategies []string
	Assumes    string // set when the proof is a trusted assumption
	Holds      func(*Set, *Facts, Fact, Operation) bool
}

// proofs is every way a fact can be discharged, by fact code. A code that is
// not listed blocks every strategy.
var proofs = map[string][]Proof{
	appendMayReplace: {{Name: "self_append", Strategies: []string{Growth}, Holds: selfAppend}},
	unmodelledCallee: {
		{Name: "audited_summary", Strategies: []string{Bytes, Regions, Growth}, Holds: auditedSummary},
		{Name: IONoRetain, Strategies: []string{Bytes, Regions, Growth}, Assumes: IONoRetain, Holds: ioContract},
		{Name: DecoderNoRetain, Strategies: []string{Typed}, Assumes: DecoderNoRetain, Holds: decoderTarget},
	},
	dynamicCall:  {{Name: IONoRetain, Strategies: []string{Bytes, Regions, Growth}, Assumes: IONoRetain, Holds: ioContract}},
	interfaceBox: {{Name: DecoderNoRetain, Strategies: []string{Typed}, Assumes: DecoderNoRetain, Holds: decoderTarget}},
	storeEscape:  {{Name: "slot_store_is_operation", Strategies: []string{Slots}, Holds: slotStore}},
}

// copyProofs discharge a fact of any code that is only about a copy of the
// elements, or about what the storage held. The collector established the
// condition by following every path that keeps the reference (Fact.copyRule).
var copyProofs = []Proof{
	{Name: stringCopies, Strategies: []string{Bytes, Growth, Slots, Typed, Regions}},
	{Name: appendSourceCopied, Strategies: []string{Bytes, Growth, Typed, Regions}},
	{Name: loadedValue, Strategies: []string{Typed}, Holds: aboutLoadedValue},
}

func (s *Set) proofFor(f *Facts, fact Fact, op Operation) *Proof {
	if limit(fact.Code) {
		return nil
	}
	for i := range copyProofs {
		if p := &copyProofs[i]; p.Name == fact.copyRule && slices.Contains(p.Strategies, op.Strategy) &&
			(p.Holds == nil || fact.Instr != nil && p.Holds(s, f, fact, op)) {
			return p
		}
	}
	table := proofs[fact.Code]
	for i := range table {
		p := &table[i]
		if slices.Contains(p.Strategies, op.Strategy) && (p.Assumes == "" || slices.Contains(s.Accept, p.Assumes)) &&
			fact.Instr != nil && p.Holds(s, f, fact, op) {
			return p
		}
	}
	return nil
}

// selfAppend: the append is one the growth rewrite replaces, and the buffer is
// what it grows, not what it reads.
func selfAppend(_ *Set, f *Facts, fact Fact, op Operation) bool {
	c, ok := fact.Instr.(*ssa.Call)
	return ok && (fact.Instr == op.At || slices.Contains(op.Group, fact.Instr)) &&
		len(c.Call.Args) == 2 && f.values[c.Call.Args[0]] && !f.values[c.Call.Args[1]]
}

// slotStore: the escape is the store being rewritten, and nothing else is
// known about the container it goes into.
func slotStore(_ *Set, f *Facts, fact Fact, op Operation) bool {
	return fact.Instr == op.At && f.holder &&
		!slices.ContainsFunc(f.Facts, func(x Fact) bool { return x.Source == SourceHolder })
}

// everyArg reports whether ok accepts each argument of the call at ins that
// refers to the storage. The index counts as in ssa.CallCommon.Args.
func everyArg(f *Facts, ins ssa.Instruction, ok func(c *ssa.CallCommon, i int) bool) bool {
	call, isCall := ins.(*ssa.Call)
	if !isCall || f.values[call.Call.Value] {
		return false
	}
	found := false
	for i, a := range call.Call.Args {
		if f.values[a] {
			found = true
			if !ok(&call.Call, i) {
				return false
			}
		}
	}
	return found
}

func auditedSummary(_ *Set, f *Facts, fact Fact, _ Operation) bool {
	return everyArg(f, fact.Instr, func(c *ssa.CallCommon, _ int) bool {
		callee := c.StaticCallee()
		if callee == nil {
			return false
		}
		eff, ok := summary.Package(callee.String())
		return ok && eff.NonRetaining()
	})
}

func ioContract(s *Set, f *Facts, fact Fact, _ Operation) bool {
	if s.retainer == nil {
		s.retainer = &struct{ fn *ssa.Function }{effects.RetainingImplementer(s.g)}
	}
	return s.retainer.fn == nil && everyArg(f, fact.Instr, func(c *ssa.CallCommon, i int) bool {
		if c.IsInvoke() {
			sig, _ := c.Method.Type().(*types.Signature)
			_, ok := summary.IOContract(c.Method.Name(), sig)
			return ok && i == 0
		}
		callee := c.StaticCallee()
		if callee == nil {
			return false
		}
		if _, ok := summary.Contract(callee.String(), i); ok {
			return true
		}
		_, ok := summary.IOContract(callee.Name(), callee.Signature)
		return ok && callee.Signature.Recv() != nil && i == 1
	})
}

// decoderTarget: the record's own pointer, boxed only to be the destination of
// a listed decoder, and no field type decodes itself.
func decoderTarget(_ *Set, f *Facts, fact Fact, _ Operation) bool {
	if mi, ok := fact.Instr.(*ssa.MakeInterface); ok {
		return decoderBox(f, mi)
	}
	return everyArg(f, fact.Instr, func(c *ssa.CallCommon, i int) bool {
		mi, ok := c.Args[i].(*ssa.MakeInterface)
		return ok && decoderBox(f, mi)
	})
}

func decoderBox(f *Facts, mi *ssa.MakeInterface) bool {
	pt, ok := mi.X.Type().Underlying().(*types.Pointer)
	if !ok || mi.X != f.value {
		return false
	}
	if _, custom := typedreset.CustomDecoder(pt.Elem()); custom {
		return false
	}
	used := false
	for _, r := range *mi.Referrers() {
		if _, ok := r.(*ssa.DebugRef); ok {
			continue
		}
		call, ok := r.(*ssa.Call)
		if !ok || call.Call.StaticCallee() == nil {
			return false
		}
		callee, args := call.Call.StaticCallee(), call.Call.Args
		if strings.HasPrefix(callee.String(), "encoding/json/v2.") {
			// Options can carry functions that see the destination.
			if c, ok := args[len(args)-1].(*ssa.Const); !ok || !c.IsNil() {
				return false
			}
		}
		n := 0
		for i, a := range args {
			if a != ssa.Value(mi) {
				continue
			}
			n++
			if callee.Signature.Recv() != nil {
				i-- // the table counts parameters after the receiver
			}
			if _, ok := summary.DecoderTarget(callee.String(), i); !ok {
				return false
			}
		}
		if n != 1 {
			return false
		}
		used = true
	}
	return used
}

func builtin(c *ssa.CallCommon) string {
	if b, ok := c.Value.(*ssa.Builtin); ok {
		return b.Name()
	}
	return ""
}

func isSlice(t types.Type) bool { _, ok := t.Underlying().(*types.Slice); return ok }

func isString(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&types.IsString != 0
}

func pointerFreeElems(t types.Type) bool {
	s, ok := t.Underlying().(*types.Slice)
	return ok && PointerFree(s.Elem())
}

// PointerFree reports whether a value of type t has no reference in it. A
// string is one.
func PointerFree(t types.Type) bool {
	switch u := t.Underlying().(type) {
	case *types.Basic:
		return u.Kind() != types.String && u.Kind() != types.UnsafePointer && u.Kind() != types.UntypedNil
	case *types.Array:
		return PointerFree(u.Elem())
	case *types.Struct:
		for f := range u.Fields() {
			if !PointerFree(f.Type()) {
				return false
			}
		}
		return true
	}
	return false
}
