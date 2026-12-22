// Package decisions writes one record per allocation, strategy and operation:
// what package ownership decides about it and what the backend emits, in the
// form shared with the independent evaluation (issue #171).
//
// The slot records are the decisions that the rewrite obeyed. For the other
// strategies package ownership is asked again, with the assumptions that this
// run accepts; TestRecordsAgreeWithObeyedDecisions (package compare) checks that
// the answers are those the rewrite obeyed.
package decisions

import (
	"encoding/json"
	"go/ast"
	"go/token"
	"go/types"
	"io"
	"os"
	"slices"
	"sort"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/allocid"
	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/appendgen"
	"github.com/anicoll/alloy/internal/flow"
	"github.com/anicoll/alloy/internal/ownership"
	"github.com/anicoll/alloy/internal/reclaim"
	"github.com/anicoll/alloy/internal/region"
	"github.com/anicoll/alloy/internal/reuse"
	"github.com/anicoll/alloy/internal/textdiff"
)

// Input is one invocation: the analyses it ran and the options it will pass to
// the backend. A strategy whose report is nil is not asked about.
type Input struct {
	Ctx      *analysis.Context
	Options  reuse.Options
	Revision string
	Flags    []string
}

type entry struct {
	id  allocid.ID
	dec *ownership.Decision
	// planID is the slot store, which the backend names instead of the
	// allocation.
	planID string
	cohort string
	// field is the slice field of a typed record whose array the decision is
	// about; "" for the record itself.
	field string
}

type builder struct {
	in    Input
	set   *ownership.Set
	sites map[string]*flow.AllocSite // by ID
	plans map[string]*reclaim.Plan
	recs  []ownership.Record
}

// Build returns one record per allocation, strategy and operation, in a
// stable order.
func Build(in Input) ([]ownership.Record, error) {
	b := &builder{in: in, set: ownership.New(in.Ctx), sites: map[string]*flow.AllocSite{}, plans: map[string]*reclaim.Plan{}}
	b.set.Accept = in.Options.AcceptAssumptions
	for _, s := range in.Ctx.AllocSites() {
		b.sites[s.ID] = s
	}
	if in.Options.Plans != nil {
		for i := range in.Options.Plans.Plans {
			b.plans[in.Options.Plans.Plans[i].AllocationID] = &in.Options.Plans.Plans[i]
		}
	}
	o := in.Options
	alone := reuse.Options{MaxRetain: o.MaxRetain, TrustIOContract: o.TrustIOContract, AcceptAssumptions: o.AcceptAssumptions, StackAllocated: o.StackAllocated}
	for _, run := range []struct {
		strategy string
		on       bool
		entries  func() []entry
		opts     func(*reuse.Options)
	}{
		{ownership.Bytes, o.Plans != nil, b.bytes, func(x *reuse.Options) { x.Plans = o.Plans }},
		{ownership.Growth, o.Growth, b.growth, func(x *reuse.Options) { x.Growth, x.Appends = true, o.Appends }},
		{ownership.Slots, o.Slots != nil, b.slots, func(x *reuse.Options) { x.Slots = o.Slots }},
		{ownership.Typed, o.Typed != nil, b.typed, func(x *reuse.Options) { x.Typed = o.Typed }},
		{ownership.Regions, o.Regions != nil, b.regions, func(x *reuse.Options) { x.Plans, x.Regions = o.Plans, o.Regions }},
	} {
		if !run.on {
			continue
		}
		opts := alone
		run.opts(&opts)
		if err := b.emit(run.strategy, run.entries(), opts); err != nil {
			return nil, err
		}
	}
	return b.recs, nil
}

// Write writes one JSON object per line.
func Write(w io.Writer, recs []ownership.Record) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	for _, r := range recs {
		if err := enc.Encode(r); err != nil {
			return err
		}
	}
	return nil
}

// Strategy names the strategy a backend site belongs to.
func Strategy(s reuse.Site) string {
	switch {
	case s.Region != "":
		return ownership.Regions
	case s.Kind == "growth":
		return ownership.Growth
	case s.Kind == "slot":
		return ownership.Slots
	case s.Kind != "":
		return ownership.Typed
	}
	return ownership.Bytes
}

// emit runs one strategy alone and adds what it does to each decision.
func (b *builder) emit(strategy string, entries []entry, opts reuse.Options) error {
	res, err := reuse.Transform(b.in.Ctx.Prog.Packages, opts)
	if err != nil {
		return err
	}
	root := b.in.Ctx.Prog.ModuleRoot()
	diffs := map[string]string{}
	for path, src := range res.Files {
		orig, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		diffs[allocid.NormalizeFile(path)] = textdiff.Unified(allocid.ID{File: allocid.NormalizeFile(path), Line: 1}.RelativeTo(root).File, orig, src)
	}
	join := NewJoiner(b.in.Ctx)
	at := map[string][]reuse.Site{}
	for _, s := range res.Sites {
		got := Strategy(s)
		if got != strategy && !(strategy == ownership.Regions && got == ownership.Bytes) {
			continue
		}
		if s.Kind == "slot" {
			at[s.PlanID] = append(at[s.PlanID], s)
			continue
		}
		for _, id := range join.For(s) {
			at[id.String()] = append(at[id.String()], s)
		}
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].id.String() < entries[j].id.String() })
	for _, e := range entries {
		r := e.dec.Record(root)
		r.Revision, r.Cohort = b.in.Revision, e.cohort
		r.Flags = append(r.Flags, b.in.Flags...)
		key := e.id.String()
		if e.planID != "" {
			key = e.planID
		}
		reason := "the backend found no statement of a supported shape"
		for _, s := range at[key] {
			switch {
			case s.Transformed && e.field != "" && !slices.Contains(s.RetainedFields, e.field):
				reason = "the record gets a new array for this field in every iteration"
			case s.Transformed && Strategy(s) == strategy:
				r.EmittedDiff = diffs[e.id.File]
			case s.Transformed:
				reason = "the allocation keeps its own buffer: no other member of the cohort is rewritten"
			default:
				reason = s.Reason
			}
		}
		if e.dec.Authorised() && r.EmittedDiff == "" {
			r.NotEmittedReason = reason
		}
		b.recs = append(b.recs, r)
	}
	return nil
}

// planned is the obligation that rests on the site's reclamation plan.
func (b *builder) planned(p *reclaim.Plan, want reclaim.Strategy, proof string) ownership.Obligation {
	o := ownership.Obligation{Name: ownership.NotLoopCarried, Proof: proof}
	if p == nil {
		o.Blockers = []ownership.Blocker{{Name: "no_reclamation_plan", Source: "reclaim.plan"}}
		return o
	}
	if p.Strategy == want && (want != reclaim.TypedReuse || p.Typed != nil) {
		switch p.Verification.Static {
		case reclaim.StaticConditional:
			for _, a := range p.Assumptions {
				if !slices.Contains(o.Assumes, a.Code) {
					o.Assumes = append(o.Assumes, a.Code)
				}
			}
			return o
		case reclaim.StaticSatisfied:
			return o
		}
	}
	o.Proof = ""
	for _, d := range p.Declines {
		if d.Code == "no_blockers" {
			continue // the analyser's name for "there are others"
		}
		o.Blockers = append(o.Blockers, ownership.Blocker{Name: d.Code, Source: "reclaim.plan", Position: d.Position})
	}
	if len(o.Blockers) == 0 {
		o.Blockers = []ownership.Blocker{{Name: "plan_strategy_" + string(p.Strategy), Source: "reclaim.plan", Position: p.Allocation.Position}}
	}
	return o
}

func (b *builder) bytes() []entry {
	var out []entry
	for _, s := range b.in.Ctx.AllocSites() {
		if t := sliceElem(s); t == nil || flow.TypeHasPointer(t) {
			continue
		}
		op := ownership.Operation{Strategy: ownership.Bytes, Name: "replace-make-with-reuse", At: s.Instr}
		out = append(out, entry{id: s.Key, dec: b.set.Decide(b.set.Allocation(s), op, b.planned(b.plans[s.ID], reclaim.BufferReuse, "iteration_confinement"))})
	}
	return out
}

func (b *builder) typed() []entry {
	var out []entry
	for _, s := range b.in.Ctx.AllocSites() {
		a, isAlloc := s.Instr.(*ssa.Alloc)
		mk, isMake := s.Instr.(*ssa.MakeSlice)
		switch {
		case isAlloc:
			if _, ok := a.Type().Underlying().(*types.Pointer).Elem().Underlying().(*types.Struct); !ok || !a.Heap {
				continue
			}
		case !isMake || !flow.TypeHasPointer(mk.Type().Underlying().(*types.Slice).Elem()):
			continue
		}
		op := ownership.Operation{Strategy: ownership.Typed, Name: "reset-typed-value", At: s.Instr}
		facts := b.set.Allocation(s)
		dec := b.set.Decide(facts, op, b.planned(b.plans[s.ID], reclaim.TypedReuse, "iteration_confinement"))
		out = append(out, entry{id: s.Key, dec: dec})
		if !dec.Authorised() {
			continue
		}
		// Keeping the array of a slice field is a second operation on it.
		for _, d := range b.set.FieldArrays(facts) {
			out = append(out, entry{id: s.Key, dec: d.Decision, field: d.Field})
		}
	}
	return out
}

func (b *builder) regions() []entry {
	var out []entry
	for i := range b.in.Options.Regions.Regions {
		p := &b.in.Options.Regions.Regions[i]
		if p.Kind != region.KindCohort {
			continue
		}
		own := ownership.Obligation{Name: ownership.CohortInOneIteration, Proof: "region_closure"}
		if p.Properties.Eligibility != region.Eligible || p.Strategy != "region_reuse" {
			own.Proof = ""
			for _, d := range p.Declines {
				own.Blockers = append(own.Blockers, ownership.Blocker{Name: d.Code, Source: "region.plan", Position: d.Position})
			}
			if len(own.Blockers) == 0 {
				own.Blockers = []ownership.Blocker{{Name: "region_" + p.Properties.Eligibility, Source: "region.plan"}}
			}
		}
		for _, m := range p.Members {
			s := b.sites[m.Site]
			if s == nil {
				continue
			}
			op := ownership.Operation{Strategy: ownership.Regions, Name: "carve-from-cohort-slab", At: s.Instr}
			out = append(out, entry{id: s.Key, cohort: p.ID, dec: b.set.Decide(b.set.Allocation(s), op, own, b.planned(b.plans[s.ID], reclaim.BufferReuse, "iteration_confinement"))})
		}
	}
	return out
}

func (b *builder) growth() []entry {
	reports := map[string]*appendgen.Site{}
	for i := range b.in.Options.Appends.Sites {
		s := &b.in.Options.Appends.Sites[i]
		reports[s.Function+"@"+s.Position] = s
	}
	implicit, _ := b.in.Ctx.Graph.ImplicitSites()
	variable := selfAppends(b.in.Ctx)
	var out []entry
	for _, s := range implicit {
		if s.Class != flow.ImplicitAppendGrowth {
			continue
		}
		op := ownership.Operation{Strategy: ownership.Growth, Name: "retain-growth-buffer", At: s.Instr}
		// The rewrite replaces every x = append(x, ...) of one variable.
		for _, x := range implicit {
			if v := variable[s.Position]; x.Class == flow.ImplicitAppendGrowth && x.Function == s.Function && v != nil && variable[x.Position] == v {
				op.Group = append(op.Group, x.Instr)
			}
		}
		own := ownership.Obligation{Name: ownership.PreviousGenerationDead, Proof: "append_generations"}
		r := reports[s.Function.String()+"@"+b.in.Ctx.Graph.Position(s.Instr)]
		if r == nil || !slices.Contains(r.Eligible, appendgen.GrowthReuse) {
			own.Proof = ""
			if r != nil {
				for _, x := range r.Blockers {
					if x.Strategy == appendgen.GrowthReuse {
						own.Blockers = append(own.Blockers, ownership.Blocker{Name: x.Code, Source: "appendgen", Position: s.Position})
					}
				}
			}
			if len(own.Blockers) == 0 {
				own.Blockers = []ownership.Blocker{{Name: "no_append_analysis", Source: "appendgen", Position: s.Position}}
			}
		}
		out = append(out, entry{id: s.Key, dec: b.set.Decide(b.set.Growth(s), op, own)})
	}
	return out
}

// slots reports the decisions the slot analysis already made and obeys.
func (b *builder) slots() []entry {
	var out []entry
	for i := range b.in.Options.Slots.Sites {
		if s := &b.in.Options.Slots.Sites[i]; s.Decision != nil {
			out = append(out, entry{id: s.Decision.Allocation(), planID: s.ID, dec: s.Decision})
		}
	}
	return out
}

func sliceElem(s *flow.AllocSite) types.Type {
	switch x := s.Instr.(type) {
	case *ssa.MakeSlice:
		return x.Type().Underlying().(*types.Slice).Elem()
	case *ssa.Alloc:
		if arr, ok := x.Type().Underlying().(*types.Pointer).Elem().Underlying().(*types.Array); ok && x.Heap {
			return arr.Elem()
		}
	}
	return nil
}

// Joiner maps the backend's sites back to allocations.
type Joiner struct {
	byPos   map[string][]allocid.ID
	declOf  map[string][]string
	typedAt map[string]string
}

// NewJoiner indexes the allocations of one program.
func NewJoiner(ctx *analysis.Context) *Joiner {
	j := &Joiner{byPos: map[string][]allocid.ID{}, declOf: growthDecls(ctx), typedAt: typedStatements(ctx)}
	for _, s := range ctx.AllocSites() {
		if a, ok := s.Instr.(*ssa.Alloc); s.Kind != "make_slice" && !(ok && a.Heap) || s.Position == "" {
			continue
		}
		j.byPos[s.Position] = append(j.byPos[s.Position], s.Key)
	}
	implicit, _ := ctx.Graph.ImplicitSites()
	for _, s := range implicit {
		if _, ok := s.Instr.(*ssa.Call); ok && s.Class == flow.ImplicitAppendGrowth && s.Position != "" {
			j.byPos[s.Position] = append(j.byPos[s.Position], s.Key)
		}
	}
	return j
}

// For finds the allocations a backend site is about. The backend reports the
// allocation for bytes, but the declaration for growth and the statement for
// typed sites, so those are joined through the source.
func (j *Joiner) For(s reuse.Site) []allocid.ID {
	if s.Kind == "growth" {
		var out []allocid.ID
		for _, p := range j.declOf[s.Position] {
			out = append(out, j.byPos[p]...)
		}
		return out
	}
	if p := j.typedAt[s.Position]; p != "" && Strategy(s) == ownership.Typed {
		return j.byPos[p]
	}
	return j.byPos[s.Position]
}

// typedStatements maps each statement that typed reuse rewrites, x := &T{...},
// x := new(T), x := make([]T, n) and var x T, to the position of the allocation
// it makes. Other allocations may be on the same line, or inside the literal.
func typedStatements(ctx *analysis.Context) map[string]string {
	out := map[string]string{}
	for _, pkg := range ctx.Prog.Packages {
		at := func(p token.Pos) string { return pkg.Fset.Position(p).String() }
		for _, f := range pkg.Syntax {
			ast.Inspect(f, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.AssignStmt:
					if n.Tok != token.DEFINE || len(n.Rhs) != 1 {
						break
					}
					switch r := n.Rhs[0].(type) {
					case *ast.UnaryExpr:
						if lit, ok := r.X.(*ast.CompositeLit); ok && r.Op == token.AND {
							out[at(n.Pos())] = at(lit.Lbrace)
						}
					case *ast.CallExpr:
						out[at(n.Pos())] = at(r.Lparen)
					}
				case *ast.GenDecl:
					if len(n.Specs) != 1 {
						break
					}
					if v, ok := n.Specs[0].(*ast.ValueSpec); ok && len(v.Names) == 1 {
						out[at(n.Pos())] = at(v.Names[0].Pos())
					}
				}
				return true
			})
		}
	}
	return out
}

// growthDecls maps a slice variable's declaration to its appends.
func growthDecls(ctx *analysis.Context) map[string][]string {
	out := map[string][]string{}
	for _, pkg := range ctx.Prog.Packages {
		at := func(p token.Pos) string { return pkg.Fset.Position(p).String() }
		for _, f := range pkg.Syntax {
			ast.Inspect(f, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || len(call.Args) == 0 {
					return true
				}
				if fun, ok := call.Fun.(*ast.Ident); !ok || fun.Name != "append" {
					return true
				}
				if id, ok := call.Args[0].(*ast.Ident); ok {
					if v, ok := pkg.TypesInfo.Uses[id].(*types.Var); ok {
						out[at(v.Pos())] = append(out[at(v.Pos())], at(call.Lparen))
					}
				}
				return true
			})
		}
	}
	return out
}

// selfAppends maps the position of each x = append(x, ...) to the variable x.
// This is narrower than the chain that package appendgen follows, which also has
// y = append(x, ...): the rewrite does not replace that one, and the backend
// declines a chain that has it.
func selfAppends(ctx *analysis.Context) map[string]*types.Var {
	out := map[string]*types.Var{}
	for _, pkg := range ctx.Prog.Packages {
		for _, f := range pkg.Syntax {
			ast.Inspect(f, func(n ast.Node) bool {
				as, ok := n.(*ast.AssignStmt)
				if !ok || as.Tok != token.ASSIGN || len(as.Lhs) != 1 || len(as.Rhs) != 1 {
					return true
				}
				to, ok := as.Lhs[0].(*ast.Ident)
				call, isCall := as.Rhs[0].(*ast.CallExpr)
				if !ok || !isCall || len(call.Args) == 0 {
					return true
				}
				if fun, ok := call.Fun.(*ast.Ident); !ok || pkg.TypesInfo.Uses[fun] != types.Universe.Lookup("append") {
					return true
				}
				from, ok := call.Args[0].(*ast.Ident)
				if v, isVar := pkg.TypesInfo.Uses[to].(*types.Var); ok && isVar && pkg.TypesInfo.Uses[from] == types.Object(v) {
					out[pkg.Fset.Position(call.Lparen).String()] = v
				}
				return true
			})
		}
	}
	return out
}
