package ownership

import (
	"cmp"
	"fmt"
	"slices"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/allocid"
)

// Strategies.
const (
	Bytes   = "bytes"
	Growth  = "growth"
	Slots   = "slots"
	Typed   = "typed"
	Regions = "regions"
)

// Obligation names. Every record lists the shared ones.
const (
	IdentityUnique   = "identity_unique"
	NoRetention      = "no_retention"
	NoPublication    = "no_publication"
	NoUnknownEffect  = "no_unknown_effect"
	NotLoopCarried   = "not_loop_carried"
	OldValueDead     = "old_value_dead"
	OwnedStorage     = "owned_storage"
	AnalysisComplete = "analysis_complete"
	// OperationValid is listed only when it is open: the operation is not one
	// that the facts can answer for.
	OperationValid = "operation_valid"

	// Obligations of one strategy, on top of the shared ones.
	PreviousGenerationDead = "previous_generation_dead"
	CohortInOneIteration   = "cohort_in_one_iteration"
	SupportedSlot          = "supported_slot"
)

// owed names, for each strategy, the obligations that the facts cannot settle
// and the strategy has to: order, iterations and its own storage. One that the
// caller of Decide does not pass is open.
var owed = map[string][]string{
	Bytes:   {NotLoopCarried},
	Typed:   {NotLoopCarried},
	Growth:  {PreviousGenerationDead},
	Regions: {CohortInOneIteration},
	Slots:   {OldValueDead, OwnedStorage, SupportedSlot},
}

// loopOrder names the obligation in which a strategy with its own notion of an
// iteration answers for not_loop_carried.
var loopOrder = map[string]string{Growth: PreviousGenerationDead, Regions: CohortInOneIteration}

// Owed lists the obligations that a caller of Decide has to pass for strategy.
func Owed(strategy string) []string { return slices.Clone(owed[strategy]) }

// Obligation statuses.
const (
	Discharged = "discharged"
	Open       = "open"
	Assumed    = "assumed"
)

// Operation is what a strategy would do, and where.
type Operation struct {
	Strategy string
	Name     string
	At       ssa.Instruction // the program point being rewritten
	// Group is every append the growth rewrite replaces together with At.
	Group []ssa.Instruction
}

// Blocker is a reason against an operation.
type Blocker struct {
	Name     string `json:"name"`
	Source   string `json:"source"`
	Position string `json:"position,omitempty"`
	// Detail and Evidence are for reports: what happens at Position, and the
	// other program points it depends on.
	Detail   string   `json:"-"`
	Evidence []string `json:"-"`
}

// Obligation is one thing that must hold, and how it was settled. A strategy
// passes its own ones to Decide: with Blockers it is open.
type Obligation struct {
	Name     string   `json:"name"`
	Status   string   `json:"status"`
	Evidence []string `json:"evidence,omitempty"`
	Proof    string   `json:"proof,omitempty"`

	Blockers []Blocker `json:"-"`
	Assumes  []string  `json:"-"`
}

// Decision is the answer for one allocation, strategy and program point. Only
// Decide makes one, so an authorised decision never has an open obligation.
type Decision struct {
	id          allocid.ID
	op          Operation
	position    string
	obligations []Obligation
	blockers    []Blocker
	assumptions []string
	declined    bool
}

// Allocation is the canonical identity the decision is about.
func (d *Decision) Allocation() allocid.ID { return d.id }

// Authorised reports whether every obligation is settled.
func (d *Decision) Authorised() bool { return d != nil && d.obligations != nil && !d.declined }

// Open returns the blockers nothing discharged.
func (d *Decision) Open() []Blocker {
	var out []Blocker
	for _, o := range d.obligations {
		if o.Status == Open {
			out = append(out, o.Blockers...)
		}
	}
	return out
}

// Decline adds an obligation that something outside the analysed program leaves
// open. It can only take an authorisation away.
func (d *Decision) Decline(o Obligation) {
	o.Status, o.Proof = Open, ""
	o.Blockers = d.located(o.Blockers)
	d.blockers = append(d.blockers, o.Blockers...)
	for _, b := range o.Blockers {
		o.Evidence = append(append(o.Evidence, evidence(b.Position)...), b.Evidence...)
	}
	d.settle(o)
}

// located gives every blocker a position: where it has none of its own, that of
// the operation, or of the allocation.
func (d *Decision) located(bs []Blocker) []Blocker {
	bs = slices.Clone(bs)
	for i := range bs {
		bs[i].Position = cmp.Or(bs[i].Position, d.position, d.id.Position())
	}
	return bs
}

// misplaced says why op is not something that f can answer for, or returns
// nothing. The loop strategies replace the allocation itself; a slot store
// replaces what is in the slot with the allocation it stores.
func (s *Set) misplaced(f *Facts, op Operation) []Blocker {
	bad := func(code, detail string) []Blocker {
		return []Blocker{{Name: code, Source: SourceID, Detail: detail}}
	}
	if !slices.Contains([]string{Bytes, Growth, Slots, Typed, Regions}, op.Strategy) {
		return bad(UnknownStrategy, fmt.Sprintf("no rules for strategy %q", op.Strategy))
	}
	if f.set != s {
		return bad(OperationMismatch, "the facts were computed by another analysis")
	}
	if op.At == nil || op.At.Parent() == nil {
		return bad(OperationUnknown, "the operation has no program point")
	}
	if op.Strategy == Slots {
		if !f.holder {
			return bad(HolderNotTraced, "nothing is known about the slot container")
		}
		h := &holderTrace{s: s}
		if st, ok := op.At.(*ssa.Store); ok && h.identify(st) && f.container != h.key() {
			return bad(OperationMismatch, "the facts are about container "+f.container+", the store writes to "+h.key())
		}
	}
	switch {
	case f.instr == nil && s.identity(f.id) != "":
		// Not an allocation of the program: its identity is open.
	case f.instr == nil || s.sites[f.fn][f.instr] == nil:
		return bad(OperationMismatch, "the facts are not about an allocation that this analysis traced")
	case op.Strategy == Slots && Stored(op.At) != f.instr:
		return bad(OperationMismatch, "the operation does not store the allocation")
	case op.Strategy != Slots && op.At != f.instr:
		return bad(OperationMismatch, "the operation is not the allocation")
	case slices.ContainsFunc(op.Group, func(x ssa.Instruction) bool { return x == nil || x.Parent() != f.fn }):
		return bad(OperationMismatch, "an append of the group is in another function")
	}
	return nil
}

// Stored returns the instruction that allocates the value a slot store puts
// in, or nil when the value does not come from one in this function.
func Stored(store ssa.Instruction) ssa.Instruction {
	var v ssa.Value
	switch x := store.(type) {
	case *ssa.Store:
		v = x.Val
	case *ssa.MapUpdate:
		v = x.Value
	}
	for {
		sl, ok := v.(*ssa.Slice)
		if !ok {
			break
		}
		v = sl.X
	}
	switch x := v.(type) {
	case *ssa.MakeSlice:
		return x
	case *ssa.Alloc:
		return x
	case *ssa.Call:
		if builtin(&x.Call) == "append" {
			return x
		}
	}
	return nil
}

// Decide settles op for the allocation f is about. own are the strategy's
// obligations; each one it owes (Owed) and does not pass is open. Every fact
// needs a proof of its own; an unlisted code blocks.
func (s *Set) Decide(f *Facts, op Operation, own ...Obligation) *Decision {
	d := &Decision{id: f.id, op: op, position: s.Near(op.At)}
	if code := s.identity(f.id); code != "" {
		own = append(own, Obligation{Name: IdentityUnique, Blockers: []Blocker{{Name: code, Source: SourceID, Position: f.id.Position()}}})
	}
	if bs := s.misplaced(f, op); len(bs) > 0 {
		own = append(own, Obligation{Name: OperationValid, Blockers: bs})
	}
	for _, name := range owed[op.Strategy] {
		// Settled means that the caller names its proof or its blockers.
		if !slices.ContainsFunc(own, func(o Obligation) bool { return o.Name == name && (o.Proof != "" || len(o.Blockers) > 0) }) {
			own = append(slices.Clip(own), Obligation{Name: name, Blockers: []Blocker{{Name: ObligationNotPassed, Source: SourceID, Detail: "strategy " + op.Strategy + " does not say how it is settled"}}})
		}
	}
	for _, fact := range f.facts {
		b := d.located([]Blocker{{Name: fact.Code, Source: fact.Source, Position: fact.Position, Detail: fact.Detail}})[0]
		d.blockers = append(d.blockers, b)
		o := Obligation{Name: obligationOf(fact.Code), Status: Open, Evidence: evidence(b.Position), Blockers: []Blocker{b}}
		if p := s.proofFor(f, fact, op); p != nil {
			o.Status, o.Proof = Discharged, p.Name
			if p.Assumes != "" {
				o.Status, o.Assumes = Assumed, []string{p.Assumes}
			}
		}
		d.settle(o)
	}
	for _, o := range own {
		o.Blockers = d.located(o.Blockers)
		switch {
		case len(o.Blockers) > 0:
			o.Status = Open
		case slices.ContainsFunc(o.Assumes, func(a string) bool { return !slices.Contains(s.Accept, a) }):
			o.Status = Open
			for _, a := range o.Assumes {
				o.Blockers = append(o.Blockers, Blocker{Name: "assumption_not_accepted:" + a, Source: "ownership.contract", Position: f.id.Position()})
			}
		case len(o.Assumes) > 0:
			o.Status = Assumed
		default:
			o.Status = Discharged
		}
		d.blockers = append(d.blockers, o.Blockers...)
		for _, b := range o.Blockers {
			o.Evidence = append(append(o.Evidence, evidence(b.Position)...), b.Evidence...)
		}
		d.settle(o)
	}
	// What was looked for and not found is evidence too. Order was not looked
	// for here: it is in the obligation that the strategy owes for it.
	if own := loopOrder[op.Strategy]; own != "" && !slices.ContainsFunc(d.obligations, func(o Obligation) bool { return o.Name == NotLoopCarried }) {
		for _, o := range d.obligations {
			if o.Name == own {
				d.obligations = append(d.obligations, Obligation{Name: NotLoopCarried, Status: o.Status, Evidence: []string{own}, Proof: o.Proof})
			}
		}
	}
	for _, name := range []string{IdentityUnique, NoRetention, NoPublication, NoUnknownEffect, OwnedStorage, AnalysisComplete} {
		if !slices.ContainsFunc(d.obligations, func(o Obligation) bool { return o.Name == name }) {
			ev := []string{SourceTrace, SourceEffects}
			if name == IdentityUnique || name == OwnedStorage {
				ev = []string{SourceID} // the operation is at an allocation of the program
			} else if f.holder {
				ev = append(ev, SourceHolder)
			}
			d.obligations = append(d.obligations, Obligation{Name: name, Status: Discharged, Evidence: ev})
		}
	}
	slices.SortStableFunc(d.obligations, func(a, b Obligation) int {
		if a.Name != b.Name && a.Name < b.Name {
			return -1
		} else if a.Name != b.Name {
			return 1
		}
		return 0
	})
	if op.Strategy == Typed && !d.declined && op.At == f.instr {
		s.reused[f.instr] = true
	}
	slices.Sort(d.assumptions)
	d.assumptions = slices.Compact(d.assumptions)
	return d
}

// settle merges o with an obligation settled the same way.
func (d *Decision) settle(o Obligation) {
	d.declined = d.declined || o.Status == Open
	if o.Status == Assumed {
		d.assumptions = append(d.assumptions, o.Assumes...)
	}
	for i := range d.obligations {
		x := &d.obligations[i]
		if x.Name == o.Name && x.Status == o.Status && x.Proof == o.Proof {
			x.Blockers = append(x.Blockers, o.Blockers...)
			for _, e := range o.Evidence {
				if !slices.Contains(x.Evidence, e) {
					x.Evidence = append(x.Evidence, e)
				}
			}
			return
		}
	}
	d.obligations = append(d.obligations, o)
}

func evidence(pos string) []string {
	if pos == "" {
		return nil
	}
	return []string{pos}
}

// obligationOf names what a fact stands against. A code nobody listed is an
// effect nobody understood.
func obligationOf(code string) string {
	switch code {
	case storeEscape, "store_to_map", interfaceBox, "panic_escape", "closure_capture_escape", appendMayReplace,
		CalleeRetains, "prints_reference", HolderCopied, StoredInside, HeldInAggregate:
		return NoRetention
	case Returned, "returned_to_unknown_caller", Captured, Spawned, CalleeSpawns, "spawn_in_sync_callee",
		"channel_reference_transfer", "select_participation", HolderPublished, HolderConverted:
		return NoPublication
	case analysisLimitReached, SummaryNotConverged, MethodsNotEnumerated:
		return AnalysisComplete
	case AmbiguousIdentity, NoDecision:
		return IdentityUnique
	}
	return NoUnknownEffect
}

// Record is a decision in the form both workstreams read
// (handoff contract, schema 1). The execution fields belong to the evaluator.
type Record struct {
	Schema         int          `json:"schema"`
	Revision       string       `json:"revision"`
	AllocationID   allocid.ID   `json:"allocation_id"`
	Strategy       string       `json:"strategy"`
	Operation      string       `json:"operation"`
	SourcePosition string       `json:"source_position"`
	Flags          []string     `json:"flags"`
	Cohort         string       `json:"cohort,omitempty"`
	Obligations    []Obligation `json:"obligations"`
	Decision       string       `json:"decision"`
	Assumptions    []string     `json:"assumptions"`
	Blockers       []Blocker    `json:"blockers"`
	// NotEmittedReason says why an authorised operation was not emitted.
	NotEmittedReason string `json:"not_emitted_reason,omitempty"`
	EmittedDiff      string `json:"emitted_diff"`
}

// Record renders d with file names relative to root.
func (d *Decision) Record(root string) Record {
	rel := func(pos string) string {
		id, ok := allocid.ParsePositionString(pos)
		if !ok {
			return pos
		}
		return id.RelativeTo(root).Position()
	}
	r := Record{
		Schema: 1, AllocationID: d.id.RelativeTo(root), Strategy: d.op.Strategy, Operation: d.op.Name,
		SourcePosition: rel(d.position), Decision: "decline",
		Flags: []string{}, Assumptions: []string{}, Blockers: []Blocker{},
	}
	if d.Authorised() {
		r.Decision = "authorise"
	}
	r.Assumptions = append(r.Assumptions, d.assumptions...)
	for _, b := range d.blockers {
		b.Position = rel(b.Position)
		r.Blockers = append(r.Blockers, b)
	}
	for _, o := range d.obligations {
		ev := make([]string, len(o.Evidence))
		for i, e := range o.Evidence {
			ev[i] = rel(e)
		}
		r.Obligations = append(r.Obligations, Obligation{Name: o.Name, Status: o.Status, Evidence: ev, Proof: o.Proof})
	}
	return r
}
