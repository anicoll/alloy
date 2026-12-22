package appendgen

import (
	"fmt"
	"go/token"
	gotypes "go/types"
	"sort"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/flow"
)

// Use kinds: what one reference to a slice value does with its storage.
const (
	useIgnore  = "ignore"
	useLen     = "len"     // reads only the header
	useCap     = "cap"     // observes capacity
	useTouch   = "touch"   // reads or writes elements, retains nothing
	useChain   = "chain"   // operand of another append
	useDerive  = "derive"  // another header for the same storage
	useEscape  = "escape"  // may keep the storage reachable beyond the function
	useUnknown = "unknown" // not modelled: treated as an escape
)

type use struct {
	kind    string
	ins     ssa.Instruction
	derived ssa.Value
	why     string
}

// classify says what ref does with val.
func (f *funcAnalysis) classify(val ssa.Value, ref ssa.Instruction) use {
	switch r := ref.(type) {
	case *ssa.DebugRef:
		return use{kind: useIgnore, ins: ref}
	case *ssa.Call:
		switch builtinName(&r.Call) {
		case "len":
			return use{kind: useLen, ins: ref}
		case "cap":
			return use{kind: useCap, ins: ref}
		case "copy":
			return use{kind: useTouch, ins: ref, why: "copy"}
		case "append":
			if len(r.Call.Args) == 2 && r.Call.Args[0] == val {
				return use{kind: useChain, ins: ref, derived: r}
			}
			return use{kind: useTouch, ins: ref, why: "append source"}
		case "":
		default:
			return use{kind: useEscape, ins: ref, why: "builtin " + builtinName(&r.Call)}
		}
		callee := r.Call.StaticCallee()
		sum := f.sums[callee]
		if callee == nil || sum == nil || !sum.Known || len(sum.RelyingOn) > 0 {
			return use{kind: useEscape, ins: ref, why: "passed to a call with no known summary"}
		}
		for i, a := range r.Call.Args {
			if a != val {
				continue
			}
			if i >= len(sum.Params) {
				return use{kind: useEscape, ins: ref, why: "argument beyond the summarised parameters"}
			}
			p := sum.Params[i]
			if p.Retained || p.Spawned || p.SentReference || p.Captured || p.Returned || p.PanicExit {
				return use{kind: useEscape, ins: ref, why: fmt.Sprintf("callee %s retains parameter %d", callee.Name(), i)}
			}
			for _, srcs := range sum.ReturnsFromParam {
				for _, s := range srcs {
					if s == i {
						return use{kind: useEscape, ins: ref, why: "callee returns the argument"}
					}
				}
			}
		}
		return use{kind: useTouch, ins: ref, why: "non-retaining call to " + callee.Name()}
	case *ssa.Slice:
		return use{kind: useDerive, ins: ref, derived: r}
	case *ssa.Phi:
		return use{kind: useDerive, ins: ref, derived: r}
	case *ssa.IndexAddr:
		for _, rr := range *r.Referrers() {
			switch x := rr.(type) {
			case *ssa.UnOp:
				if x.Op == token.MUL {
					continue
				}
			case *ssa.Store:
				if x.Addr == ssa.Value(r) {
					continue
				}
			case *ssa.DebugRef:
				continue
			}
			return use{kind: useEscape, ins: ref, why: "interior_pointer"}
		}
		return use{kind: useTouch, ins: ref, why: "element access"}
	case *ssa.Convert:
		// string(b) copies the bytes; any other conversion may alias them.
		if basic, ok := r.Type().Underlying().(*gotypes.Basic); ok && basic.Kind() == gotypes.String {
			return use{kind: useTouch, ins: ref, why: "string conversion copies"}
		}
		return use{kind: useEscape, ins: ref, why: "conversion may alias the storage"}
	case *ssa.Return:
		return use{kind: useEscape, ins: ref, why: "returned"}
	case *ssa.Store:
		return use{kind: useEscape, ins: ref, why: "stored"}
	case *ssa.MakeClosure:
		return use{kind: useEscape, ins: ref, why: "captured by a closure"}
	case *ssa.MakeInterface:
		return use{kind: useEscape, ins: ref, why: "converted to an interface"}
	case *ssa.Send, *ssa.MapUpdate, *ssa.Go, *ssa.Defer, *ssa.Panic:
		return use{kind: useEscape, ins: ref, why: fmt.Sprintf("%T", ref)}
	}
	return use{kind: useUnknown, ins: ref, why: fmt.Sprintf("unmodelled %T", ref)}
}

// closure collects the headers that refer to root's storage (root, its
// reslices and merges) and optionally follows appends to their results.
type closure struct {
	vals   []ssa.Value
	kinds  map[ssa.Value]string
	uses   []use
	owners map[ssa.Value]ssa.Value // value -> value it was derived from
}

func (f *funcAnalysis) collect(root ssa.Value, followAppends bool) *closure {
	cl := &closure{kinds: map[ssa.Value]string{root: "header"}, owners: map[ssa.Value]ssa.Value{}}
	work := []ssa.Value{root}
	for len(work) > 0 {
		v := work[0]
		work = work[1:]
		cl.vals = append(cl.vals, v)
		refs := v.Referrers()
		if refs == nil {
			continue
		}
		for _, ref := range *refs {
			u := f.classify(v, ref)
			if u.kind == useIgnore {
				continue
			}
			follow := u.kind == useDerive || (followAppends && u.kind == useChain)
			if follow && u.derived != nil {
				if _, seen := cl.kinds[u.derived]; !seen {
					k := "reslice"
					if _, isPhi := u.derived.(*ssa.Phi); isPhi {
						k = "merge"
					}
					if u.kind == useChain {
						k = "append_result"
					}
					cl.kinds[u.derived] = k
					cl.owners[u.derived] = v
					work = append(work, u.derived)
				}
			}
			cl.uses = append(cl.uses, use{kind: u.kind, ins: u.ins, derived: v, why: u.why})
		}
	}
	return cl
}

// reachableFrom reports the blocks reachable from start by at least one
// edge without entering cut.
func reachableFrom(start, cut *ssa.BasicBlock) map[*ssa.BasicBlock]bool {
	seen := map[*ssa.BasicBlock]bool{}
	var walk func(b *ssa.BasicBlock)
	walk = func(b *ssa.BasicBlock) {
		for _, s := range b.Succs {
			if s == cut || seen[s] {
				continue
			}
			seen[s] = true
			walk(s)
		}
	}
	walk(start)
	return seen
}

func instrIndex(b *ssa.BasicBlock, ins ssa.Instruction) int {
	for i, x := range b.Instrs {
		if x == ins {
			return i
		}
	}
	return -1
}

// after reports whether ins can execute after app, reading the same
// definition of def that app read. A path that passes through def's own
// block redefines it (a loop-header phi, or an assignment re-executed), so
// the later read sees a different value and does not count.
func after(app *ssa.Call, def ssa.Value, ins ssa.Instruction) bool {
	var cut *ssa.BasicBlock
	if di, ok := def.(ssa.Instruction); ok {
		cut = di.Block()
	}
	locs := []struct {
		b   *ssa.BasicBlock
		idx int
	}{{ins.Block(), instrIndex(ins.Block(), ins)}}
	if phi, ok := ins.(*ssa.Phi); ok {
		locs = locs[:0]
		for i, e := range phi.Edges {
			if e == def {
				pred := phi.Block().Preds[i]
				locs = append(locs, struct {
					b   *ssa.BasicBlock
					idx int
				}{pred, len(pred.Instrs)})
			}
		}
	}
	ab := app.Block()
	reach := reachableFrom(ab, cut)
	for _, l := range locs {
		if l.b == ab && l.idx > instrIndex(ab, app) {
			return true
		}
		if reach[l.b] {
			return true
		}
	}
	return false
}

// before reports whether ins can execute before app on a path where both
// read the same definition of def. A loop-exit return of a loop-header phi
// and an append in the loop body are on exclusive paths from the header, so
// the returned value is not an earlier reference to the storage app grows.
func before(app *ssa.Call, def ssa.Value, ins ssa.Instruction) bool {
	var cut *ssa.BasicBlock
	if di, ok := def.(ssa.Instruction); ok {
		cut = di.Block()
	}
	ab, ub := app.Block(), ins.Block()
	if ab == ub && instrIndex(ub, ins) < instrIndex(ab, app) {
		return true
	}
	// ins runs before app when app is reachable from ins without crossing
	// the definition.
	return reachableFrom(ub, cut)[ab]
}

func (f *funcAnalysis) aliasOf(cl *closure, v ssa.Value, u use) Alias {
	pos := f.g.ValuePosition(v)
	if pos == "" && u.ins != nil {
		pos = f.pos(u.ins)
	}
	return Alias{Kind: cl.kinds[v], Value: flow.DescribeValue(v), Position: pos, Use: u.why}
}

func (f *funcAnalysis) decide(site *Site, c *ssa.Call, op, st *info) {
	operand := c.Call.Args[0]
	// Every header for the operand's storage counts, including the header
	// the operand was resliced from.
	prev := f.collect(rootOf(operand), false)
	chain := f.collect(c, true)

	var retained, escaped, capObs, resultEscapes bool
	var surviving []Alias
	for _, u := range prev.uses {
		switch u.kind {
		case useCap:
			capObs = true
		case useEscape, useUnknown:
			// Counts only when it can happen to the same definition the
			// append grows: before it (already published) or after it.
			if before(c, u.derived, u.ins) || after(c, u.derived, u.ins) {
				escaped = true
				surviving = append(surviving, f.aliasOf(prev, u.derived, use{ins: u.ins, why: "escapes: " + u.why}))
			}
		case useTouch, useChain:
			if u.ins == ssa.Instruction(c) && u.kind == useChain {
				// The append itself is a later use only when it can run
				// again on the same definition (a loop that does not
				// redefine the operand).
				if after(c, u.derived, u.ins) {
					retained = true
					surviving = append(surviving, f.aliasOf(prev, u.derived, use{ins: u.ins, why: "reused by the next execution of this append"}))
				}
				continue
			}
			if after(c, u.derived, u.ins) {
				retained = true
				surviving = append(surviving, f.aliasOf(prev, u.derived, use{ins: u.ins, why: u.why + " after the append"}))
			}
		}
	}
	for _, u := range chain.uses {
		switch u.kind {
		case useCap:
			capObs = true
		case useEscape, useUnknown:
			resultEscapes = true
		}
	}

	op0 := f.state[operand]
	hasStorage := false
	allExclusive := true
	for g := range op0.gens {
		if g.Kind == KindNil {
			continue
		}
		hasStorage = true
		if g.Owner != "exclusive" {
			allExclusive = false
		}
	}
	resultOwner := "exclusive"
	for g := range st.gens {
		switch {
		case g.Owner == "borrowed":
			resultOwner = "borrowed"
		case g.Owner != "exclusive" && resultOwner != "borrowed":
			resultOwner = "unknown"
		}
	}
	site.ResultOwner = resultOwner
	overlap := rootOf(c.Call.Args[0]) == rootOf(c.Call.Args[1])
	if overlap {
		site.Facts = append(site.Facts, SourceOverlaps)
	}
	sort.Slice(surviving, func(i, j int) bool { return surviving[i].Position < surviving[j].Position })
	site.SurvivingAliases = surviving

	replacing := site.Class != AppendInPlace
	if replacing {
		switch {
		case escaped:
			site.Facts = append(site.Facts, PreviousEscaped)
		case retained:
			site.Facts = append(site.Facts, PreviousRetained)
		default:
			site.Facts = append(site.Facts, PreviousDead)
		}
	}
	if capObs {
		site.Facts = append(site.Facts, CapObservable)
	}
	if resultEscapes {
		site.Facts = append(site.Facts, ResultEscapes)
	}
	if replacing && site.InLoop {
		site.Facts = append(site.Facts, GrowthUnknown)
	}
	if _, isLoad := operand.(*ssa.UnOp); isLoad || (replacing && (retained || escaped) && site.InLoop) {
		site.Facts = append(site.Facts, OverlapUnknown)
	}

	block := func(s Strategy, code, detail string) {
		site.Blockers = append(site.Blockers, Blocker{Strategy: s, Code: code, Detail: detail})
	}
	prevDead := !replacing || (!retained && !escaped)
	prevCode := PreviousRetained
	if escaped {
		prevCode = PreviousEscaped
	}

	// Strategy C: record that the replaced generation could be retired.
	switch {
	case !replacing:
		block(GenerationRetirement, "append_in_place", "no storage is replaced")
	case escaped:
		block(GenerationRetirement, PreviousEscaped, "a header for the old storage escapes")
	case retained:
		block(GenerationRetirement, PreviousRetained, "a header for the old storage is used after the append")
	case hasStorage && !allExclusive:
		block(GenerationRetirement, "storage_not_exclusive", "the replaced storage is owned elsewhere")
	default:
		site.Eligible = append(site.Eligible, GenerationRetirement)
	}

	// Strategy B: reuse the growth storage across completed operations.
	switch {
	case !replacing:
		block(GrowthReuse, "append_in_place", "no growth happens")
	case overlap:
		block(GrowthReuse, SourceOverlaps, "the append reads from the storage it writes")
	case resultOwner != "exclusive":
		block(GrowthReuse, "storage_not_exclusive", "the result may refer to storage owned elsewhere")
	case resultEscapes:
		block(GrowthReuse, ResultEscapes, "the grown slice leaves the function or is retained")
	case capObs:
		block(GrowthReuse, CapObservable, "capacity is observed")
	case !prevDead:
		block(GrowthReuse, prevCode, "a previous generation survives")
	default:
		site.Eligible = append(site.Eligible, GrowthReuse)
	}

	// Strategy A: size the first allocation. Needs a bound and no
	// observable capacity or identity.
	switch {
	case !replacing:
		block(CapacityPreallocation, "append_in_place", "no growth happens")
	case overlap:
		block(CapacityPreallocation, SourceOverlaps, "the append reads from the storage it writes")
	case resultOwner != "exclusive":
		block(CapacityPreallocation, "storage_not_exclusive", "the result may refer to storage owned elsewhere")
	case resultEscapes:
		block(CapacityPreallocation, ResultEscapes, "preallocation changes capacity and aliasing visible to the caller")
	case capObs:
		block(CapacityPreallocation, CapObservable, "capacity is observed")
	case !prevDead:
		block(CapacityPreallocation, prevCode, "a previous generation survives")
	case site.InLoop && replacing:
		block(CapacityPreallocation, GrowthUnknown, "no bound on the growth is established")
	default:
		site.Eligible = append(site.Eligible, CapacityPreallocation)
	}

	block(BoundedRotation, OverlapUnknown, "research extension: generation overlap is not bounded")
	if site.Eligible == nil {
		site.Eligible = []Strategy{}
	}
	if site.Facts == nil {
		site.Facts = []string{}
	}
}

// rootOf follows reslices back to the value that owns the header chain.
func rootOf(v ssa.Value) ssa.Value {
	for {
		s, ok := v.(*ssa.Slice)
		if !ok {
			return v
		}
		v = s.X
	}
}

func summarise(rep *Report) {
	s := &rep.Summary
	for _, x := range rep.Generations {
		if x.LoopCarried {
			s.LoopCarriedGens++
		}
	}
	for _, x := range rep.Sites {
		s.Appends++
		switch x.Class {
		case AppendInPlace:
			s.InPlace++
		case AppendReplaces:
			s.Replaces++
		case AppendMayReplace:
			s.MayReplace++
		}
		if x.InLoop {
			s.InLoop++
		}
		for _, fct := range x.Facts {
			switch fct {
			case PreviousDead:
				s.PreviousDead++
			case PreviousRetained:
				s.PreviousRetained++
			case PreviousEscaped:
				s.PreviousEscaped++
			case CapObservable:
				s.CapObservable++
			}
		}
		for _, st := range x.Eligible {
			switch st {
			case GrowthReuse:
				s.EligibleGrowthReu++
			case CapacityPreallocation:
				s.EligiblePrealloc++
			case GenerationRetirement:
				s.EligibleRetire++
			}
		}
	}
}
