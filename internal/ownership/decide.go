package ownership

import (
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
)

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
	d.blockers = append(d.blockers, o.Blockers...)
	for _, b := range o.Blockers {
		o.Evidence = append(append(o.Evidence, evidence(b.Position)...), b.Evidence...)
	}
	d.settle(o)
}

// Decide settles op for the allocation f is about. own are the strategy's
// obligations. Every fact needs a proof of its own; an unlisted code blocks.
func (s *Set) Decide(f *Facts, op Operation, own ...Obligation) *Decision {
	d := &Decision{id: f.ID, op: op, position: s.g.Position(op.At)}
	if code := s.identity(f.ID); code != "" {
		own = append(own, Obligation{Name: IdentityUnique, Blockers: []Blocker{{Name: code, Source: SourceID, Position: f.ID.Position()}}})
	}
	for _, fact := range f.Facts {
		b := Blocker{Name: fact.Code, Source: fact.Source, Position: fact.Position}
		d.blockers = append(d.blockers, b)
		o := Obligation{Name: obligationOf(fact.Code), Status: Open, Evidence: evidence(fact.Position), Blockers: []Blocker{b}}
		if p := s.proofFor(f, fact, op); p != nil {
			o.Status, o.Proof = Discharged, p.Name
			if p.Assumes != "" {
				o.Status, o.Assumes = Assumed, []string{p.Assumes}
			}
		}
		d.settle(o)
	}
	for _, o := range own {
		switch {
		case len(o.Blockers) > 0:
			o.Status = Open
		case slices.ContainsFunc(o.Assumes, func(a string) bool { return !slices.Contains(s.Accept, a) }):
			o.Status = Open
			for _, a := range o.Assumes {
				o.Blockers = append(o.Blockers, Blocker{Name: "assumption_not_accepted:" + a, Source: "ownership.contract", Position: f.ID.Position()})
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
	// What was looked for and not found is evidence too.
	last := NotLoopCarried
	if op.Strategy == Slots {
		last = OldValueDead
	}
	for _, name := range []string{IdentityUnique, NoRetention, NoPublication, NoUnknownEffect, last, OwnedStorage, AnalysisComplete} {
		if !slices.ContainsFunc(d.obligations, func(o Obligation) bool { return o.Name == name }) {
			ev := []string{SourceTrace, SourceEffects}
			if name == IdentityUnique {
				ev = []string{SourceID}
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
		CalleeRetains, "prints_reference", HolderCopied:
		return NoRetention
	case Returned, "returned_to_unknown_caller", Captured, Spawned, CalleeSpawns, "spawn_in_sync_callee",
		"channel_reference_transfer", "select_participation", HolderPublished, HolderConverted:
		return NoPublication
	case analysisLimitReached, SummaryNotConverged:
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
