// Package iterlife proves, for an allocation inside a loop, whether every
// object it creates is confined to a single iteration of that loop.
//
// A loop allocation site is conservatively unknown to the general analyser
// because one static site may stand for several simultaneously live runtime
// objects. This package answers the narrower question needed for storage
// reuse: can any reference derived from an iteration's object still be
// reachable when the next iteration begins? If not, one physical buffer can
// back every iteration's logical object.
//
// The analysis works on SSA. It tracks the backing allocation separately
// from the slice headers that refer to it (reslices, full slice
// expressions, element addresses, merges), requires every use to be a
// modelled non-retaining access, and fails closed on anything else. The
// supported loop subset is documented in LIMITATIONS.md §11.
package iterlife

import (
	"fmt"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"sort"
	"strings"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/effects"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/summary"
	"github.com/anicoll/alloy/internal/typedreset"
)

// Rejection categories (issue #44 §8).
const (
	CatLoopCarriedAlias       = "loop_carried_alias"
	CatUnknownCallEffect      = "unknown_call_effect"
	CatUnresolvedBacking      = "unresolved_backing_storage"
	CatUnsupportedControlFlow = "unsupported_control_flow"
	CatUnresolvedPanicPath    = "unresolved_panic_path"
	CatUnverifiedContract     = "unverified_contract"
	CatObservableIdentity     = "observable_identity"
	CatConcurrentAlias        = "concurrent_surviving_alias"
	CatUnsupportedTransform   = "unsupported_transformation"
)

// Eligibility values.
const (
	// Static: every obligation is discharged by proof or language rules.
	Static = "static"
	// Conditional: eligible only if the listed trusted assumptions hold.
	Conditional = "conditional"
	// Ineligible: some obligation failed; ordinary allocation is kept.
	Ineligible = "ineligible"
	// NotApplicable: the site is not a slice allocated inside a loop.
	NotApplicable = "not_applicable"
)

// Obligation statuses.
const (
	Satisfied = "satisfied"
	Assumed   = "assumed"
	Failed    = "failed"
)

// Reason is one failed obligation, with a witness position.
type Reason struct {
	Category string `json:"category"`
	Code     string `json:"code"`
	Detail   string `json:"detail"`
	Position string `json:"position,omitempty"`
}

// Obligation is one proof obligation and how it was discharged.
type Obligation struct {
	Code   string `json:"code"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

// Assumption is an unproved premise the eligibility depends on.
type Assumption struct {
	Code     string           `json:"code"`
	Detail   string           `json:"detail"`
	Function string           `json:"function,omitempty"`
	Position string           `json:"position,omitempty"`
	Evidence summary.Evidence `json:"evidence"`
	// Source names what the premise is believed on.
	Source string `json:"source"`
}

// Alias is one value that refers to the site's backing storage.
type Alias struct {
	Kind     string `json:"kind"` // allocation, reslice, full_slice, element_address, merge, call_result, loaded_reference
	Position string `json:"position,omitempty"`
	Value    string `json:"value"`
}

// CopyUse records a copy that reads or writes the buffer.
type CopyUse struct {
	Role     string `json:"role"` // dst or src
	Position string `json:"position,omitempty"`
	// FullOverwrite is set when the copy destination is the allocation
	// itself and its source has exactly the allocation's length, so every
	// element is written before any read in program order of the copy.
	FullOverwrite bool `json:"full_overwrite,omitempty"`
}

// CallUse records a call that receives the buffer.
type CallUse struct {
	Callee   string           `json:"callee"`
	ArgIndex int              `json:"arg_index"`
	Position string           `json:"position,omitempty"`
	Evidence summary.Evidence `json:"evidence"`
	Note     string           `json:"note,omitempty"`
}

// Loop describes the loop whose iterations bound the lifetime.
type Loop struct {
	Header  string   `json:"header"`
	Blocks  int      `json:"blocks"`
	Latches []string `json:"latches,omitempty"`
}

// Release is the iteration boundary at which the logical object ends.
type Release struct {
	Kind     string `json:"kind"` // iteration_end
	Position string `json:"position,omitempty"`
}

// Verdict is the per-iteration lifetime result for one allocation site.
type Verdict struct {
	SiteID      string       `json:"site_id"`
	Eligibility string       `json:"eligibility"`
	Loop        *Loop        `json:"loop,omitempty"`
	Aliases     []Alias      `json:"aliases,omitempty"`
	Copies      []CopyUse    `json:"copies,omitempty"`
	Calls       []CallUse    `json:"calls,omitempty"`
	Releases    []Release    `json:"releases,omitempty"`
	Obligations []Obligation `json:"obligations,omitempty"`
	Assumptions []Assumption `json:"assumptions,omitempty"`
	Reasons     []Reason     `json:"reasons,omitempty"`
}

type analysis struct {
	g    *flow.Graph
	site *flow.AllocSite
	sums effects.Summaries
	loop map[*ssa.BasicBlock]bool
	hdr  *ssa.BasicBlock
	// set has every value that refers to the site's storage, or to memory that
	// may hold such a reference, with the number of loads through it that may
	// still yield one (flow.Trace.Loads): 0 for a reference to the storage.
	set map[ssa.Value]int
	// late holds the blocks outside the loop that run after it was left from
	// a back-edge block, that is after an iteration ran to its end.
	late  map[*ssa.BasicBlock]bool
	queue []ssa.Value
	v     *Verdict
	seenR map[string]bool
	seenA map[string]bool
}

// Analyse decides whether site's objects are confined to one iteration of
// the innermost loop containing it.
func Analyse(g *flow.Graph, site *flow.AllocSite, sums effects.Summaries) *Verdict {
	v := &Verdict{SiteID: site.ID, Eligibility: NotApplicable}
	if !site.InLoop || !isBufferSite(site) {
		return v
	}
	a := &analysis{g: g, site: site, sums: sums, set: map[ssa.Value]int{}, v: v, seenR: map[string]bool{}, seenA: map[string]bool{}}
	hdr, blocks, latches := innermostLoop(site.Instr.Block())
	if hdr == nil {
		v.Eligibility = Ineligible
		a.reject(CatUnsupportedControlFlow, "irreducible_loop", "no natural loop (no header dominates a back edge) contains the allocation", site.Instr)
		return v
	}
	a.loop, a.hdr = blocks, hdr
	a.late = lateBlocks(hdr, blocks, latches)
	v.Loop = &Loop{Header: blockPos(g, hdr), Blocks: len(blocks)}
	for _, l := range latches {
		v.Loop.Latches = append(v.Loop.Latches, blockPos(g, l))
		v.Releases = append(v.Releases, Release{Kind: "iteration_end", Position: blockPos(g, l)})
	}
	if hasBypassCycle(site.Instr.Block(), hdr) {
		a.reject(CatUnsupportedControlFlow, "cycle_bypasses_header", "the allocation lies on a control-flow cycle that does not pass through the loop header", site.Instr)
	}

	a.add(site.Value, "allocation", 0)
	for len(a.queue) > 0 && len(v.Reasons) == 0 {
		x := a.queue[0]
		a.queue = a.queue[1:]
		refs := x.Referrers()
		if refs == nil {
			continue
		}
		for _, ins := range *refs {
			// A value reaches a later iteration only through a merge at the
			// loop header, which use() rejects. It can also outlive its
			// iteration by leaving the loop from a back-edge block.
			if a.outlives(x, ins) {
				a.reject(CatLoopCarriedAlias, "latch_exit_alias", "a reference derived from an iteration's allocation is used after the loop is left from its back edge, when that iteration has ended", ins)
				continue
			}
			a.use(x, ins)
		}
	}
	a.obligations()
	switch {
	case len(v.Reasons) > 0:
		v.Eligibility = Ineligible
	case len(v.Assumptions) > 0:
		v.Eligibility = Conditional
	default:
		v.Eligibility = Static
	}
	sortVerdict(v)
	return v
}

// add tracks x with the given number of loads. A value that was tracked with a
// smaller one is looked at again. Numbers only go up and lie between -AnyLoads
// and AnyLoads, so a value is looked at 2*AnyLoads+1 times at most, however the
// callees call each other.
func (a *analysis) add(x ssa.Value, kind string, loads int) {
	old, seen := a.set[x]
	if seen && loads <= old {
		return
	}
	a.set[x] = loads
	a.queue = append(a.queue, x)
	if seen {
		return
	}
	a.v.Aliases = append(a.v.Aliases, Alias{Kind: kind, Position: a.g.ValuePosition(x), Value: flow.DescribeValue(x)})
}

func (a *analysis) reject(cat, code, detail string, at ssa.Instruction) {
	key := code + "|" + a.g.Position(at)
	if a.seenR[key] {
		return
	}
	a.seenR[key] = true
	a.v.Reasons = append(a.v.Reasons, Reason{Category: cat, Code: code, Detail: detail, Position: a.g.Position(at)})
}

func (a *analysis) assume(as Assumption) {
	key := as.Code + "|" + as.Function + "|" + as.Position
	if a.seenA[key] {
		return
	}
	a.seenA[key] = true
	a.v.Assumptions = append(a.v.Assumptions, as)
}

// lateBlocks returns the blocks outside the loop reachable from an exit of a
// latch. A loop that tests for its exit after the body (go/ssa lowers
// "for range n" so) is left there once the iteration has completed, so what
// runs next is not part of that iteration; an exit from anywhere else is a
// break or return inside it, or the header, which a surviving value reaches
// only through a header merge.
func lateBlocks(hdr *ssa.BasicBlock, loop map[*ssa.BasicBlock]bool, latches []*ssa.BasicBlock) map[*ssa.BasicBlock]bool {
	late := map[*ssa.BasicBlock]bool{}
	var stack []*ssa.BasicBlock
	for _, l := range latches {
		// A header that is its own latch exits after its body as well.
		stack = append(stack, l.Succs...)
	}
	for len(stack) > 0 {
		x := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if loop[x] || late[x] {
			continue
		}
		late[x] = true
		stack = append(stack, x.Succs...)
	}
	return late
}

// outlives reports whether ins uses x, a value made inside the loop, after a
// latch exit: directly in a late block, or as the incoming value of a merge
// along an edge from a latch or a late block.
func (a *analysis) outlives(x ssa.Value, ins ssa.Instruction) bool {
	def, ok := x.(ssa.Instruction)
	if !ok || !a.loop[def.Block()] || a.loop[ins.Block()] {
		return false
	}
	switch ins := ins.(type) {
	case *ssa.DebugRef:
		return false
	case *ssa.Phi:
		for i, e := range ins.Edges {
			pred := ins.Block().Preds[i]
			if e == x && (a.late[pred] || a.loop[pred] && slices.Contains(pred.Succs, a.hdr)) {
				return true
			}
		}
		return false
	}
	return a.late[ins.Block()]
}

// use classifies one instruction that refers to the tracked value x.
func (a *analysis) use(x ssa.Value, ins ssa.Instruction) {
	switch ins := ins.(type) {
	case *ssa.DebugRef:
		return
	case *ssa.Slice:
		if ins.X != x {
			a.reject(CatUnresolvedBacking, "alias_used_as_bound", "alias used as a slice bound", ins)
			return
		}
		kind := "reslice"
		switch {
		case ins.X == a.site.Value:
			kind = "header" // the slice header over the allocated array
		case ins.Max != nil:
			kind = "full_slice"
		}
		a.add(ins, kind, a.set[x])
	case *ssa.IndexAddr:
		if ins.X != x {
			a.reject(CatUnresolvedBacking, "alias_used_as_index", "alias used as an index", ins)
			return
		}
		a.add(ins, "element_address", a.set[x])
	case *ssa.FieldAddr:
		if ins.X != x {
			a.reject(CatUnresolvedBacking, "alias_used_as_field_base", "alias used as a field address base", ins)
			return
		}
		// An interior pointer into the record: it is a derived reference
		// and is tracked like the record itself.
		a.add(ins, "field_address", a.set[x])
	case *ssa.UnOp:
		if ins.Op == token.MUL && ins.X == x {
			a.load(x, ins)
			return
		}
		a.reject(CatUnresolvedBacking, "unsupported_unop", "unsupported unary use of an alias", ins)
	case *ssa.Store:
		if ins.Addr == x && ins.Val != x {
			return // write through an element address
		}
		if cell, ok := ins.Addr.(*ssa.Alloc); ok && ins.Val == x && capturedByClosure(cell) {
			a.reject(CatConcurrentAlias, "closure_capture", "alias held in a variable captured by a closure that may outlive the iteration", ins)
			return
		}
		a.reject(CatUnresolvedBacking, "alias_stored", "an alias is stored into memory that may outlive the iteration", ins)
	case *ssa.Phi:
		if ins.Block() == a.hdr {
			for i, e := range ins.Edges {
				if e == x && a.loop[ins.Block().Preds[i]] {
					a.reject(CatLoopCarriedAlias, "back_edge_alias", "a reference derived from this iteration's allocation reaches the next iteration through a loop-header merge", ins)
					return
				}
			}
			return
		}
		a.add(ins, "merge", a.set[x])
	case *ssa.BinOp:
		if (ins.Op == token.EQL || ins.Op == token.NEQ) && isNil(ins.X) != isNil(ins.Y) {
			return // nil comparison
		}
		a.reject(CatObservableIdentity, "alias_compared", "an alias is compared with a non-nil value", ins)
	case *ssa.Convert:
		if b, ok := ins.Type().Underlying().(*types.Basic); ok && b.Kind() == types.String {
			return // string(b) copies the bytes
		}
		a.reject(CatObservableIdentity, "alias_converted", "alias converted to a type that may share storage", ins)
	case *ssa.Call:
		a.call(x, ins, ins.Common())
	case *ssa.Go:
		a.reject(CatConcurrentAlias, "goroutine_argument", "alias passed to a goroutine", ins)
	case *ssa.Defer:
		a.reject(CatUnsupportedControlFlow, "deferred_use", "alias passed to a deferred call", ins)
	case *ssa.MakeClosure:
		a.reject(CatConcurrentAlias, "closure_capture", "alias captured by a closure that may outlive the iteration", ins)
	case *ssa.MakeInterface:
		a.boxed(x, ins)
	case *ssa.Return:
		a.reject(CatUnresolvedBacking, "returned", "alias returned from the function", ins)
	case *ssa.Send:
		a.reject(CatConcurrentAlias, "channel_send", "alias sent on a channel", ins)
	case *ssa.Panic:
		a.reject(CatUnresolvedPanicPath, "panic_value", "alias used as a panic value", ins)
	default:
		a.reject(CatUnresolvedBacking, "unmodelled_use", fmt.Sprintf("alias used by an unmodelled instruction (%T)", ins), ins)
	}
}

// load handles a value read through x. The storage itself yields its contents,
// which are not a reference to it. Memory that may hold a reference yields that.
func (a *analysis) load(x ssa.Value, ins *ssa.UnOp) {
	if !flow.CarriesStorage(ins.Type()) {
		return
	}
	n := a.set[x]
	switch {
	case n > 0:
		a.add(ins, "loaded_reference", flow.AfterLoad(n))
	case !a.holdsReferences():
		// Storage without references yields none, so x is not what it was
		// taken for. As long as the numbers are upper bounds this does not
		// happen: a value with the number 0 refers to the storage or a part of
		// it, and Go's types give such a value no element that is a reference
		// (conversions through unsafe are rejected). It is a second check on
		// the numbers, not a rule of its own.
		a.add(ins, "loaded_reference", flow.AnyLoads)
	}
}

// holdsReferences reports whether the site's own storage can hold references.
func (a *analysis) holdsReferences() bool {
	switch t := a.site.Value.Type().Underlying().(type) {
	case *types.Pointer:
		return flow.CarriesStorage(t.Elem())
	case *types.Slice:
		return flow.CarriesStorage(t.Elem())
	}
	return true
}

// boxed handles a tracked pointer converted to an interface. It is accepted
// only when the interface value goes nowhere but the destination argument of
// a decoder with a trusted contract, and the destination type has no
// decoding methods of its own; the result is conditional on that contract.
func (a *analysis) boxed(x ssa.Value, mi *ssa.MakeInterface) {
	reject := func(code, detail string) { a.reject(CatUnresolvedBacking, code, detail, mi) }
	if !IsRecordSite(a.site) || x != a.site.Value {
		// Only the record's own pointer: a derived address boxed into an
		// interface is a different object to the decoder.
		reject("interface_box", "alias boxed into an interface value")
		return
	}
	refs := mi.Referrers()
	if refs == nil || len(*refs) == 0 {
		reject("interface_box", "alias boxed into an interface value")
		return
	}
	pt, _ := x.Type().Underlying().(*types.Pointer)
	for _, r := range *refs {
		call, ok := r.(*ssa.Call)
		if !ok || call.Common().IsInvoke() {
			if _, isDebug := r.(*ssa.DebugRef); isDebug {
				continue
			}
			reject("interface_box", "alias boxed into an interface value that is not only a decoder destination")
			return
		}
		callee := call.Common().StaticCallee()
		if callee == nil {
			reject("interface_box", "alias boxed into an interface passed to a call whose target is not statically known")
			return
		}
		idx := -1
		for i, arg := range call.Common().Args {
			if arg == mi {
				if idx >= 0 {
					reject("interface_box", "alias boxed into an interface passed twice")
					return
				}
				idx = i
			}
		}
		name := callee.String()
		if callee.Signature.Recv() != nil && idx >= 0 {
			// Args include the receiver for a concrete method call; the
			// contract table counts parameters after it.
			idx--
		}
		// json/v2 options can carry caller functions that receive pointers
		// into the destination.
		if args := call.Common().Args; strings.HasPrefix(name, "encoding/json/v2.") && !isNil(args[len(args)-1]) {
			a.reject(CatUnknownCallEffect, "decoder_options", "decoder options may supply functions that keep a pointer to the destination", call)
			return
		}
		eff, ok := summary.DecoderTarget(name, idx)
		if !ok {
			reject("interface_box", "alias boxed into an interface passed to "+name+", which has no decoder contract")
			return
		}
		if pt != nil {
			if path, custom := typedreset.CustomDecoder(pt.Elem()); custom {
				a.reject(CatUnknownCallEffect, "custom_decoder", "the destination type has decoding methods of its own at "+path+"; they may keep a pointer to the destination", call)
				return
			}
		}
		pos := a.g.Position(call)
		a.v.Calls = append(a.v.Calls, CallUse{Callee: name, ArgIndex: idx, Position: pos, Evidence: eff.Evidence, Note: eff.Note})
		a.assume(Assumption{
			Source:   "observed behaviour of the standard library",
			Code:     "decoder_no_retain",
			Detail:   "a standard-library decoder writes through its destination during the call and keeps no reference to it (observed behaviour, not a documented guarantee)",
			Function: name, Position: pos, Evidence: summary.EvidenceTrustedContract,
		})
	}
}

func isNil(v ssa.Value) bool {
	c, ok := v.(*ssa.Const)
	return ok && c.IsNil()
}

// call classifies a call that receives the tracked value as an argument.
func (a *analysis) call(x ssa.Value, call *ssa.Call, c *ssa.CallCommon) {
	pos := a.g.Position(call)
	n := len(c.Args)
	for i, arg := range c.Args {
		if arg != x {
			continue
		}
		if b, ok := c.Value.(*ssa.Builtin); ok {
			eff, ok := summary.Builtin(b.Name(), i, n)
			if !ok {
				code, cat := "unmodelled_builtin", CatUnknownCallEffect
				if b.Name() == "append" {
					code, cat = "append_may_alias", CatUnresolvedBacking
				}
				if b.Name() == "print" || b.Name() == "println" {
					code, cat = "prints_reference", CatObservableIdentity
				}
				a.reject(cat, code, "builtin "+b.Name()+" may retain, alias or expose the buffer", call)
				continue
			}
			if sl, ok := x.Type().Underlying().(*types.Slice); ok && eff.Read && a.set[x] > 0 && flow.CarriesStorage(sl.Elem()) {
				a.reject(CatUnresolvedBacking, "alias_stored", "builtin "+b.Name()+" copies elements that may be references to the storage", call)
				continue
			}
			a.v.Calls = append(a.v.Calls, CallUse{Callee: b.Name(), ArgIndex: i, Position: pos, Evidence: eff.Evidence, Note: eff.Note})
			if b.Name() == "copy" {
				a.recordCopy(call, c, i)
			}
			continue
		}
		a.userCall(x, call, c, i, pos)
	}
	if c.Value == x {
		a.reject(CatUnknownCallEffect, "called_as_function", "alias is itself called", call)
	}
}

func (a *analysis) userCall(x ssa.Value, call *ssa.Call, c *ssa.CallCommon, i int, pos string) {
	if c.IsInvoke() {
		sig, _ := c.Method.Type().(*types.Signature)
		// For an invoke call the receiver is not in Args, so the argument
		// index is the method parameter index.
		if eff, ok := summary.IOContract(c.Method.Name(), sig); ok && i == 0 {
			if a.violated(call) {
				return
			}
			a.contract(call, c.Method.FullName(), eff, i, pos)
			return
		}
		a.reject(CatUnknownCallEffect, "interface_method", "alias passed to interface method "+c.Method.Name()+" with no summary", call)
		return
	}
	callee := c.StaticCallee()
	if callee == nil {
		a.reject(CatUnknownCallEffect, "dynamic_call", "alias passed to a call whose target is not statically known", call)
		return
	}
	name := callee.String()
	if s := a.sums[callee]; s != nil && i < len(s.Params) {
		ps := s.Params[i]
		if ps.Retained || ps.Spawned || ps.Captured || ps.SentReference {
			a.reject(CatUnknownCallEffect, "callee_retains", fmt.Sprintf("callee %s may retain parameter %d", name, i), call)
			return
		}
		if ps.Returned {
			// The callee returns an alias of the argument: follow it.
			followed := false
			for _, r := range slices.Sorted(maps.Keys(s.ReturnsFromParam)) {
				if s.ReturnsArgAsResult(r, i) {
					if rv := a.g.ResultValue(call, r); rv != nil {
						a.add(rv, "call_result", flow.SumLoads(a.set[x], s.ResultLoads(r, i)))
						followed = true
					}
				}
			}
			if !followed {
				a.reject(CatUnresolvedBacking, "returned_alias_lost", "callee returns an alias that could not be followed", call)
				return
			}
		}
		evidence := summary.EvidenceInferredStatic
		if len(s.RelyingOn) > 0 {
			// The summary is only as good as the contracts under it.
			evidence = summary.EvidenceTrustedContract
			on := strings.Join(s.RelyingOn, "; ")
			a.assume(Assumption{
				Code:     "external_contract",
				Detail:   "explicit external contracts hold (not checked): " + on,
				Function: name, Position: pos, Evidence: evidence, Source: on,
			})
		}
		a.v.Calls = append(a.v.Calls, CallUse{Callee: name, ArgIndex: i, Position: pos, Evidence: evidence,
			Note: "parameter is neither retained, spawned, captured nor sent"})
		return
	}
	if eff, ok := summary.Package(name); ok {
		a.v.Calls = append(a.v.Calls, CallUse{Callee: name, ArgIndex: i, Position: pos, Evidence: eff.Evidence, Note: eff.Note})
		return
	}
	if eff, ok := summary.Contract(name, i); ok {
		if a.violated(call) {
			return
		}
		a.contract(call, name, eff, i, pos)
		return
	}
	// A concrete method with the Read/Write shape of an io contract.
	if callee.Signature.Recv() != nil && i >= 1 {
		if eff, ok := summary.IOContract(callee.Name(), callee.Signature); ok && i == 1 {
			if a.violated(call) {
				return
			}
			a.contract(call, name, eff, i, pos)
			return
		}
	}
	a.reject(CatUnknownCallEffect, "no_summary", fmt.Sprintf("callee %s has no body in scope and no summary", name), call)
}

// violated rejects the site when a method in the program breaks the io
// contract the caller is about to assume.
func (a *analysis) violated(call *ssa.Call) bool {
	fn := effects.RetainingImplementer(a.g)
	if fn == nil {
		return false
	}
	a.reject(CatUnverifiedContract, "contract_violated_in_program", "the io no-retain contract is not assumed: "+fn.String()+" may retain the slice", call)
	return true
}

func (a *analysis) contract(call *ssa.Call, fn string, eff summary.ParamEffect, i int, pos string) {
	a.v.Calls = append(a.v.Calls, CallUse{Callee: fn, ArgIndex: i, Position: pos, Evidence: eff.Evidence, Note: eff.Note})
	a.assume(Assumption{
		Code:     "io_no_retain",
		Detail:   "implementations of io.Reader.Read / io.Writer.Write do not retain the slice they are given (source: io.Reader and io.Writer documentation; not checked)",
		Function: fn, Position: pos, Evidence: summary.EvidenceTrustedContract,
		Source: "io.Reader and io.Writer documentation",
	})
}

func (a *analysis) recordCopy(call *ssa.Call, c *ssa.CallCommon, idx int) {
	role := "src"
	if idx == 0 {
		role = "dst"
	}
	cu := CopyUse{Role: role, Position: a.g.Position(call)}
	if idx == 0 && len(c.Args) == 2 && c.Args[0] == a.site.Value {
		if mk, ok := a.site.Instr.(*ssa.MakeSlice); ok {
			if lc, ok := mk.Len.(*ssa.Call); ok {
				if b, ok := lc.Call.Value.(*ssa.Builtin); ok && b.Name() == "len" && len(lc.Call.Args) == 1 && lc.Call.Args[0] == c.Args[1] {
					cu.FullOverwrite = true
				}
			}
		}
	}
	a.v.Copies = append(a.v.Copies, cu)
}

// obligations records how each lifetime obligation was discharged.
func (a *analysis) obligations() {
	v := a.v
	failed := func(cats ...string) bool {
		for _, r := range v.Reasons {
			for _, c := range cats {
				if r.Category == c {
					return true
				}
			}
		}
		return false
	}
	st := func(bad bool) string {
		if bad {
			return Failed
		}
		return Satisfied
	}
	v.Obligations = []Obligation{
		{Code: "fresh_allocation_per_iteration", Status: Satisfied, Detail: "the make executes anew in every iteration"},
		{Code: "no_loop_carried_alias", Status: st(failed(CatLoopCarriedAlias)), Detail: "no derived reference reaches the loop header or leaves the loop"},
		{Code: "no_closure_or_goroutine_alias", Status: st(failed(CatConcurrentAlias)), Detail: "no derived reference is captured, sent or spawned"},
		{Code: "no_retention_in_longer_lived_object", Status: st(failed(CatUnresolvedBacking)), Detail: "no derived reference is stored, boxed, returned or appended"},
	}
	callStatus := st(failed(CatUnknownCallEffect, CatUnverifiedContract, CatObservableIdentity))
	detail := "every callee receiving the buffer is summarised as non-retaining"
	if callStatus == Satisfied && len(v.Assumptions) > 0 {
		callStatus, detail = Assumed, "relies on trusted contracts listed under assumptions"
	}
	v.Obligations = append(v.Obligations,
		Obligation{Code: "no_retention_by_callee", Status: callStatus, Detail: detail},
		Obligation{Code: "access_completes_before_reuse", Status: st(len(v.Reasons) > 0), Detail: "follows from confinement to the iteration: no derived reference survives the back edge"},
		Obligation{Code: "panic_and_defer_paths", Status: st(failed(CatUnresolvedPanicPath, CatUnsupportedControlFlow)), Detail: "reuse frees nothing, so a panic or early exit only abandons the buffer to the garbage collector; deferred uses of the buffer are rejected"},
	)
}

func sortVerdict(v *Verdict) {
	sort.SliceStable(v.Reasons, func(i, j int) bool { return v.Reasons[i].Position < v.Reasons[j].Position })
	sort.SliceStable(v.Calls, func(i, j int) bool { return v.Calls[i].Position < v.Calls[j].Position })
	sort.SliceStable(v.Copies, func(i, j int) bool { return v.Copies[i].Position < v.Copies[j].Position })
	sort.SliceStable(v.Assumptions, func(i, j int) bool { return v.Assumptions[i].Position < v.Assumptions[j].Position })
}

func blockPos(g *flow.Graph, b *ssa.BasicBlock) string {
	for _, ins := range b.Instrs {
		if p := g.Position(ins); p != "" {
			return p
		}
	}
	return ""
}

// InnermostLoop is the exported form of innermostLoop for analyses that need
// loop membership of an allocation block.
func InnermostLoop(b *ssa.BasicBlock) (*ssa.BasicBlock, map[*ssa.BasicBlock]bool, []*ssa.BasicBlock) {
	return innermostLoop(b)
}

// innermostLoop finds the smallest natural loop containing b, returning its
// header, member blocks and latch blocks (sources of back edges).
func innermostLoop(b *ssa.BasicBlock) (*ssa.BasicBlock, map[*ssa.BasicBlock]bool, []*ssa.BasicBlock) {
	fn := b.Parent()
	type loop struct {
		hdr     *ssa.BasicBlock
		blocks  map[*ssa.BasicBlock]bool
		latches []*ssa.BasicBlock
	}
	loops := map[*ssa.BasicBlock]*loop{}
	for _, t := range fn.Blocks {
		for _, h := range t.Succs {
			if !h.Dominates(t) {
				continue
			}
			l := loops[h]
			if l == nil {
				l = &loop{hdr: h, blocks: map[*ssa.BasicBlock]bool{h: true}}
				loops[h] = l
			}
			l.latches = append(l.latches, t)
			stack := []*ssa.BasicBlock{t}
			for len(stack) > 0 {
				x := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				if l.blocks[x] {
					continue
				}
				l.blocks[x] = true
				stack = append(stack, x.Preds...)
			}
		}
	}
	var best *loop
	for _, l := range loops {
		if !l.blocks[b] {
			continue
		}
		if best == nil || len(l.blocks) < len(best.blocks) {
			best = l
		}
	}
	if best == nil {
		return nil, nil, nil
	}
	sort.Slice(best.latches, func(i, j int) bool { return best.latches[i].Index < best.latches[j].Index })
	return best.hdr, best.blocks, best.latches
}

// IsRecordSite reports whether site allocates a typed record: a heap
// allocation of a struct (what `&T{}` and `new(T)` lower to).
func IsRecordSite(site *flow.AllocSite) bool {
	x, ok := site.Instr.(*ssa.Alloc)
	if !ok || !x.Heap {
		return false
	}
	p, ok := x.Type().Underlying().(*types.Pointer)
	if !ok {
		return false
	}
	_, ok = p.Elem().Underlying().(*types.Struct)
	return ok
}

// isBufferSite reports whether site is tracked per iteration: a slice
// allocation (a MakeSlice, or the constant-size form go/ssa lowers to a
// heap array allocation) or a typed record (issue #78).
func isBufferSite(site *flow.AllocSite) bool {
	if IsRecordSite(site) {
		return true
	}
	switch x := site.Instr.(type) {
	case *ssa.MakeSlice:
		return true
	case *ssa.Alloc:
		if !x.Heap {
			return false
		}
		p, ok := x.Type().Underlying().(*types.Pointer)
		if !ok {
			return false
		}
		_, ok = p.Elem().Underlying().(*types.Array)
		return ok
	}
	return false
}

// hasBypassCycle reports whether b can reach itself without passing through
// hdr, i.e. whether a cycle exists that the loop header does not mediate
// (an irreducible region), where header-merge reasoning would be unsound.
func hasBypassCycle(b, hdr *ssa.BasicBlock) bool {
	seen := map[*ssa.BasicBlock]bool{}
	stack := append([]*ssa.BasicBlock{}, b.Succs...)
	for len(stack) > 0 {
		x := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if x == hdr || seen[x] {
			continue
		}
		if x == b {
			return true
		}
		seen[x] = true
		stack = append(stack, x.Succs...)
	}
	return false
}

// capturedByClosure reports whether the variable cell is bound by a closure.
func capturedByClosure(cell *ssa.Alloc) bool {
	if cell.Referrers() == nil {
		return false
	}
	for _, r := range *cell.Referrers() {
		if mc, ok := r.(*ssa.MakeClosure); ok {
			for _, b := range mc.Bindings {
				if b == cell {
					return true
				}
			}
		}
	}
	return false
}
