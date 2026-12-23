// Package loopown asks the shared ownership decision (package ownership, issue
// #171) for the strategies that reuse storage across the iterations of a loop:
// bytes, growth, typed and regions.
//
// It adds two obligations. A loop strategy owes them because its rewrite edits
// source that several functions and several builds share: every instantiation of a
// generic function that can run must have been analysed (instances.go), and what
// was analysed must call the same functions in a test build (testbuild.go).
package loopown

import (
	"slices"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/iterlife"
	"github.com/anicoll/alloy/internal/ownership"
	"github.com/anicoll/alloy/internal/summary"
)

// Authority answers for one program. Facts are computed once per allocation,
// however many strategies ask.
type Authority struct {
	ctx       *analysis.Context
	set       *ownership.Set
	instances *instances
	tests     *testBuild
}

type memoKey struct{}

// For returns the authority over ctx, shared by every caller.
func For(ctx *analysis.Context) *Authority {
	return ctx.Memo(memoKey{}, func() any {
		set := ownership.New(ctx)
		// Which assumptions are accepted is the rewriter's choice. The answer
		// names the ones it rests on, and the plan is conditional on them.
		set.Accept = []string{ownership.IONoRetain, ownership.DecoderNoRetain}
		return &Authority{ctx: ctx, set: set, instances: &instances{ctx: ctx}}
	}).(*Authority)
}

// Answer is the shared decision about one allocation and strategy.
type Answer struct {
	Decision *ownership.Decision
	// Open are the blockers that nothing discharged; empty when authorised.
	Open []ownership.Blocker
	// Assumes names the trusted assumptions the authorisation rests on.
	Assumes []string
}

// Allocation decides whether strategy may perform operation at the allocation
// of site.
func (a *Authority) Allocation(site *flow.AllocSite, strategy, operation string, own ...ownership.Obligation) Answer {
	op := ownership.Operation{Strategy: strategy, Name: operation, At: site.Instr}
	return a.answer(a.set.Allocation(site), op, own)
}

// KeepableFields names the slice fields of the record allocated at site whose
// arrays an authorised typed rewrite may also use again.
func (a *Authority) KeepableFields(site *flow.AllocSite) []string {
	var out []string
	for _, d := range a.set.FieldArrays(a.set.Allocation(site)) {
		if d.Authorised() {
			out = append(out, d.Field)
		}
	}
	return out
}

// Growth decides whether the storage that the append of site grows may be kept.
// group is every append the rewrite replaces together with it.
func (a *Authority) Growth(site *flow.ImplicitSite, group []ssa.Instruction, operation string, own ...ownership.Obligation) Answer {
	op := ownership.Operation{Strategy: ownership.Growth, Name: operation, At: site.Instr, Group: group}
	return a.answer(a.set.Growth(site), op, own)
}

func (a *Authority) answer(f *ownership.Facts, op ownership.Operation, own []ownership.Obligation) Answer {
	pos := a.ctx.Graph.Position(op.At)
	if b := a.instances.missing(op.At.Parent()); b != nil {
		b.Position = pos
		own = append(slices.Clone(own), ownership.Obligation{Name: "every_instantiation_analysed", Blockers: []ownership.Blocker{*b}})
	}
	d := a.set.Decide(f, op, own...)
	if d.Authorised() {
		a.inTestBuild(d, op, d.Record("").Assumptions, pos)
	}
	ans := Answer{Decision: d, Open: d.Open()}
	if !d.Authorised() && len(ans.Open) == 0 {
		ans.Open = []ownership.Blocker{{Name: ownership.NoDecision, Source: ownership.SourceID, Position: pos}}
	}
	if len(ans.Open) == 0 {
		ans.Assumes = d.Record("").Assumptions
	}
	return ans
}

// Assumption describes a trusted assumption for a report. detail is empty for
// a code this package does not know, which no rewriter may accept.
func Assumption(code, position string) iterlife.Assumption {
	as := iterlife.Assumption{Code: code, Position: position, Evidence: summary.EvidenceTrustedContract, Source: "shared ownership decision"}
	switch code {
	case ownership.IONoRetain:
		as.Detail = "implementations of io.Reader.Read / io.Writer.Write do not retain the slice they are given (not checked)"
	case ownership.DecoderNoRetain:
		as.Detail = "a standard-library decoder keeps no reference to its destination (observed behaviour, not a documented guarantee)"
	}
	return as
}

// Detail explains an open blocker in a report line.
func Detail(b ownership.Blocker) string {
	if b.Detail != "" {
		return b.Detail
	}
	return "the shared ownership decision leaves it open (" + b.Source + ")"
}
