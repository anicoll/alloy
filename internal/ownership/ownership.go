// Package ownership holds the one decision every reuse strategy shares: may
// storage be reused at a program point, given everything that may still reach
// it (issue #171, docs/research/171/design.md)?
//
// Facts come from the deep flow trace, the effect summaries and, for a slot
// container, the holder trace. A fact blocks unless the proof table has a row
// that discharges its code for the strategy and that row's condition holds at
// the fact's own instruction. A strategy cannot remove a fact; it can only add
// obligations of its own.
//
// The package imports none of the strategies.
package ownership

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"golang.org/x/tools/go/ssa"

	"github.com/anicoll/alloy/internal/allocid"
	"github.com/anicoll/alloy/internal/analysis"
	"github.com/anicoll/alloy/internal/effects"
	"github.com/anicoll/alloy/internal/flow"
)

// Fact sources.
const (
	SourceTrace   = "flow.trace"
	SourceEffects = "effects.summary"
	SourceHolder  = "ownership.holder"
	SourceID      = "ownership.identity"
)

// Fact codes that neither flow nor effects defines.
const (
	Returned             = "returned"
	Captured             = "captured"
	Spawned              = "spawned"
	CalleeRetains        = "callee_retains"
	CalleeSpawns         = "callee_spawns"
	CalleeUnknown        = "callee_unknown"
	SummaryNotConverged  = "summary_not_converged"
	ExternalContract     = "external_contract"
	AmbiguousIdentity    = "ambiguous_allocation_identity"
	NoDecision           = "no_decision_for_allocation"
	HolderPublished      = "holder_published"
	HolderCopied         = "holder_copied"
	HolderConverted      = "holder_type_converted"
	HolderReflect        = "holder_reaches_reflect_or_unsafe"
	HolderNotIdentified  = "holder_not_identified"
	AccessorNotAnalysed  = "accessor_not_analysed"
	CallersNotAnalysed   = "callers_not_analysed"
	MethodsNotEnumerated = "methods_not_enumerated"
	// StoredInside: a reference to the storage is stored in memory that the
	// trace follows, such as the storage itself or an object it points to. No
	// proof discharges it: from there on a load may yield the reference.
	StoredInside = "stored_in_followed_memory"
	// HeldInAggregate: a struct or an array that the walk reached as a value
	// may hold a reference to the storage among others.
	HeldInAggregate = "held_in_aggregate"
	// FieldNotOnlyRead: a slice field whose array would be kept is set by the
	// program, or its address is taken.
	FieldNotOnlyRead     = "field_not_only_read"
	UnknownStrategy      = "unknown_strategy"
	OperationUnknown     = "operation_not_identified"
	OperationMismatch    = "operation_not_about_allocation"
	HolderNotTraced      = "holder_not_traced"
	HolderElsewhere      = "holder_from_another_analysis"
	ObligationNotPassed  = "obligation_not_passed"
	RecordNotReused      = "record_not_reused"
	stringCopies         = "string_conversion_copies"
	appendSourceCopied   = "append_source_copied"
	loadedValue          = "loaded_value_is_not_the_storage"
	unmodelledCallee     = "unmodelled_callee"
	dynamicCall          = "dynamic_call"
	storeEscape          = "store_escape"
	interfaceBox         = "interface_box"
	appendMayReplace     = "append_may_replace"
	analysisLimitReached = "analysis_limit_exceeded"
)

// Fact is one thing that may keep storage reachable, or that the analysis
// could not follow.
type Fact struct {
	Code     string
	Source   string
	Instr    ssa.Instruction // the program point; nil only for limits
	Value    ssa.Value       // the reference it is about, when known
	Position string
	Detail   string // for people
	// copyRule names the rule by which every path from the storage to this
	// fact loses the reference: a copy of the elements, or a load of what the
	// storage holds. "" when some path keeps the reference.
	copyRule string
}

func (f Fact) key() Fact { f.Value, f.copyRule, f.Detail = nil, "", ""; return f }

// Facts is everything known about one allocation. No facts means nothing was
// found and everything was followed. Only a Set makes one that Decide accepts,
// and nothing outside this package can change it.
type Facts struct {
	id    allocid.ID
	facts []Fact
	set   *Set // that computed them

	value  ssa.Value
	instr  ssa.Instruction // allocates the storage
	fn     *ssa.Function
	values map[ssa.Value]bool // every reference the traces reached
	// refs is the part of values that can refer to the storage itself, without
	// what was loaded from it (loaded.go). nil if the storage holds no references.
	refs   map[ssa.Value]bool
	holder bool // the slot container was traced as well
	// container names the slot container that was traced, "" if the store
	// does not name one.
	container string
	// starts are the addresses of the slot container, when f is about one.
	starts map[ssa.Value][]string
}

// ID is the allocation the facts are about.
func (f *Facts) ID() allocid.ID { return f.id }

// List returns a copy of the facts.
func (f *Facts) List() []Fact { return slices.Clone(f.facts) }

// With adds the facts about the slot container an allocation is stored in. It
// refuses anything that Holder of the same Set did not return: the two would be
// about different programs. The result then has no container and a fact that no
// proof discharges.
func (f *Facts) With(holder *Facts) *Facts {
	u := *f
	if holder == nil || !holder.holder || holder.instr != nil || holder.set == nil || holder.set != f.set {
		u.holder, u.container = false, ""
		u.facts = append(slices.Clone(f.facts), Fact{Code: HolderElsewhere, Source: SourceHolder, Detail: "the container was not traced by the analysis that traced the allocation"})
		return &u
	}
	u.facts = append(slices.Clone(f.facts), holder.facts...)
	u.holder, u.container = true, holder.container
	return &u
}

// Unknown returns facts for a stored value that no allocation of the program
// makes. Decide declines them for want of an identity.
func (s *Set) Unknown(function string) *Facts {
	return &Facts{set: s, id: allocid.ID{Function: function}}
}

// Set computes facts over one analysis context and keeps them: a site is
// traced once however many strategies ask.
type Set struct {
	ctx  *analysis.Context
	g    *flow.Graph
	sums effects.Summaries
	// Accept lists the trusted assumptions in force. A proof that rests on
	// any other one leaves its obligation open.
	Accept []string
	// ClosedWorld says that no code outside the loaded program can run
	// against it: the program is a set of test binaries.
	ClosedWorld bool

	sites    map[*ssa.Function]map[ssa.Instruction]*Facts
	byPos    map[allocid.PositionKey][]allocated
	byName   map[string]*effects.Summary
	holders  map[string]*Facts
	world    *world
	retainer *struct{ fn *ssa.Function }
	// reused holds the allocations of the records that a typed decision of
	// this set authorised to reuse (FieldArrays).
	reused map[ssa.Instruction]bool
}

type allocated struct {
	id allocid.ID
	fn *ssa.Function
}

// New returns an empty set over ctx.
func New(ctx *analysis.Context) *Set {
	return &Set{ctx: ctx, g: ctx.Graph, sums: ctx.Summaries, sites: map[*ssa.Function]map[ssa.Instruction]*Facts{}, holders: map[string]*Facts{}, reused: map[ssa.Instruction]bool{}}
}

// Allocation returns the facts about the storage site allocates.
func (s *Set) Allocation(site *flow.AllocSite) *Facts {
	return s.about(site.Key, site, site.Instr, site.Value)
}

// Growth returns the facts about the storage a growing append may allocate.
func (s *Set) Growth(site *flow.ImplicitSite) *Facts {
	v, _ := site.Instr.(ssa.Value)
	return s.about(site.Key, nil, site.Instr, v)
}

func (s *Set) about(id allocid.ID, site *flow.AllocSite, ins ssa.Instruction, v ssa.Value) *Facts {
	fn := ins.Parent()
	if f := s.sites[fn][ins]; f != nil {
		return f
	}
	f := &Facts{id: id, set: s, value: v, instr: ins, fn: fn, values: map[ssa.Value]bool{}}
	full := s.collect(site, v, ins, nil, f.values)
	var str, app bool
	for v := range f.values {
		for _, u := range s.g.Uses[v] {
			str, app = str || copiesToString(v, u), app || copiedByAppend(v, u)
		}
	}
	// A fact that disappears when a copy is not followed is about the copy. A
	// trace that stopped early says nothing by what it lacks.
	stopped := func(facts []Fact) bool {
		return slices.ContainsFunc(facts, func(x Fact) bool { return limit(x.Code) })
	}
	discharge := func(rule string, rest []Fact) {
		left := map[Fact]bool{}
		for _, x := range rest {
			left[x.key()] = true
		}
		for i := range full {
			if full[i].copyRule == "" && !left[full[i].key()] {
				full[i].copyRule = rule
			}
		}
	}
	missing := func(rule string, on bool, cut func(ssa.Value, flow.Use) bool) {
		if !on || stopped(full) {
			return
		}
		rest := s.collect(site, v, ins, cut, map[ssa.Value]bool{})
		if stopped(rest) {
			return
		}
		discharge(rule, rest)
	}
	missing(stringCopies, str, copiesToString)
	missing(appendSourceCopied, app, copiedByAppend)
	missing(appendSourceCopied, str && app, copied)
	if holdsReferences(v) && !stopped(full) {
		refs := map[ssa.Value]bool{}
		rest := s.collect(site, v, ins, loadsContent, refs)
		rest = append(rest, s.storedInside(f, refs, rest)...)
		// What the full walk took for a store into its own memory can be an
		// escape here, and a store inside is a fact whether or not anything is
		// loaded.
		for _, x := range rest {
			if !slices.ContainsFunc(full, func(y Fact) bool { return y.key() == x.key() }) {
				full = append(full, x)
			}
		}
		if !stopped(rest) {
			f.refs = refs
			discharge(loadedValue, rest)
		}
	}
	f.facts = full
	if s.sites[fn] == nil {
		s.sites[fn] = map[ssa.Instruction]*Facts{}
	}
	s.sites[fn][ins] = f
	return f
}

// copiesToString reports string(v) of a slice, which copies the elements.
func copiesToString(v ssa.Value, u flow.Use) bool {
	c, ok := u.Instr.(*ssa.Convert)
	return ok && c.X == v && isSlice(v.Type()) && isString(c.Type())
}

// copiedByAppend reports append(x, v...) where v is only the source and its
// elements hold no pointers: the elements are copied and v is not kept.
func copiedByAppend(v ssa.Value, u flow.Use) bool {
	c, ok := u.Instr.(*ssa.Call)
	return ok && builtin(&c.Call) == "append" && len(c.Call.Args) == 2 &&
		c.Call.Args[1] == v && c.Call.Args[0] != v && pointerFreeElems(v.Type())
}

func copied(v ssa.Value, u flow.Use) bool { return copiesToString(v, u) || copiedByAppend(v, u) }

// collect unites what the deep trace and the callee summaries say. Either one
// holding a fact is enough, so a gap in one is covered by the other.
func (s *Set) collect(site *flow.AllocSite, v ssa.Value, alloc ssa.Instruction, cut func(ssa.Value, flow.Use) bool, values map[ssa.Value]bool) []Fact {
	var out []Fact
	fn := alloc.Parent()
	add := func(code, source, detail string, ins ssa.Instruction, val ssa.Value) {
		f := Fact{Code: code, Source: source, Instr: ins, Value: val, Position: s.Near(cmp.Or(ins, alloc)), Detail: detail}
		if !slices.ContainsFunc(out, func(x Fact) bool { return x.key() == f.key() }) {
			out = append(out, f)
		}
	}
	deep := s.g.TraceCut(site, map[ssa.Value][]string{v: {"alloc"}}, flow.DeepMode, cut)
	for v := range deep.Values {
		values[v] = true
	}
	for _, b := range deep.Blockers {
		add(b.Code, SourceTrace, b.Detail, b.Instr, b.Value)
	}
	for _, r := range deep.Returns {
		if r.Func == fn {
			add(Returned, SourceTrace, "", r.Instr, r.Value)
		}
	}
	for _, c := range deep.Captures {
		add(Captured, SourceTrace, "", c.Instr, c.Binding)
	}
	for _, sp := range deep.Spawns {
		add(Spawned, SourceTrace, "", sp.Instr, sp.Value)
	}
	for _, c := range deep.Contracts {
		add(ExternalContract, SourceTrace, "", c.Instr, nil)
	}

	starts := map[ssa.Value][]string{v: {"alloc"}}
	var local *flow.Trace
	for added := true; added; {
		added = false
		local = s.g.TraceCut(site, starts, flow.LocalMode, cut)
		for _, e := range local.Edges {
			sum := s.sums[e.Callee]
			if e.Kind != "call" || sum == nil {
				continue
			}
			for res := range sum.ReturnsFromParam {
				if !sum.ReturnsArgAsResult(res, e.ArgIndex) {
					continue
				}
				if rv := s.g.ResultValue(e.Instr, res); rv != nil && starts[rv] == nil {
					starts[rv], added = []string{"result"}, true
				}
			}
		}
	}
	for v := range local.Values {
		values[v] = true
	}
	for _, b := range local.Blockers {
		add(b.Code, SourceEffects, b.Detail, b.Instr, b.Value)
	}
	for _, r := range local.Returns {
		add(Returned, SourceEffects, "", r.Instr, r.Value)
	}
	for _, c := range local.Captures {
		add(Captured, SourceEffects, "", c.Instr, c.Binding)
	}
	for _, e := range local.Edges {
		if e.ArgIndex < 0 {
			continue
		}
		if code := s.calleeFact(e); code != "" {
			add(code, SourceEffects, describeCallee(e), e.Instr, e.Value)
		}
	}
	if !holdsReferences(v) {
		for _, st := range s.strayStores(deep, local) {
			if !slices.ContainsFunc(out, func(x Fact) bool { return x.Instr == st }) {
				add(StoredInside, SourceTrace, "a reference to the storage is stored otherwise than directly in a local variable", st, st.Val)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b Fact) int {
		return cmp.Or(cmp.Compare(a.Position, b.Position), cmp.Compare(a.Code, b.Code), cmp.Compare(a.Source, b.Source))
	})
	return out
}

func describeCallee(e flow.CallEdge) string {
	if e.Callee == nil {
		return ""
	}
	return "passed to " + e.Callee.String()
}

// limit reports a fact that the analysis stopped before it had looked at
// everything. What it did not see is unknown, so no proof discharges it.
func limit(code string) bool { return obligationOf(code) == AnalysisComplete }

// calleeFact is what the callee's summary says about the argument at e.
func (s *Set) calleeFact(e flow.CallEdge) string {
	switch {
	case e.Kind == "go":
		return Spawned
	case e.Kind != "call":
		return "deferred_use"
	case e.Callee == nil:
		return dynamicCall
	}
	sum := s.sums[e.Callee]
	if sum == nil || len(sum.Params) <= e.ArgIndex {
		return unmodelledCallee
	}
	p := sum.Params[e.ArgIndex]
	switch {
	case p.Retained && !sum.Known && s.stale(sum):
		return SummaryNotConverged
	case p.Retained && !sum.Known:
		return CalleeUnknown
	case p.Retained || p.Captured || p.SentReference || p.PanicExit:
		return CalleeRetains
	case p.Spawned:
		return CalleeSpawns
	case len(sum.RelyingOn) > 0:
		return ExternalContract
	}
	return ""
}

// stale reports a summary whose computation stopped at the round limit: it
// still calls a callee unknown that the last round summarised.
func (s *Set) stale(sum *effects.Summary) bool {
	if s.byName == nil {
		s.byName = map[string]*effects.Summary{}
		for fn, x := range s.sums {
			s.byName[fn.String()] = x
		}
	}
	seen := map[*effects.Summary]bool{}
	var walk func(x *effects.Summary) bool
	walk = func(x *effects.Summary) bool {
		if seen[x] {
			return false
		}
		seen[x] = true
		for _, why := range x.UnknownReasons {
			name, ok := strings.CutPrefix(why, "callee_unknown:")
			if c := s.byName[name]; ok && c != nil && (c.Known || walk(c)) {
				return true
			}
		}
		return false
	}
	return walk(sum)
}

// identity checks that the rewriter, which joins on file, line and column,
// can mean only this allocation or other instantiations of it.
func (s *Set) identity(id allocid.ID) string {
	if id.Synthetic() || id.Column == 0 || !id.Disambiguated() {
		return NoDecision
	}
	if s.byPos == nil {
		s.byPos = map[allocid.PositionKey][]allocated{}
		add := func(id allocid.ID, fn *ssa.Function) {
			k := posKey(id)
			s.byPos[k] = append(s.byPos[k], allocated{id, fn})
		}
		for _, x := range s.ctx.AllocSites() {
			if a, ok := x.Instr.(*ssa.Alloc); ok && !a.Heap {
				continue
			}
			add(x.Key, x.Function)
		}
		implicit, _ := s.g.ImplicitSites()
		for _, x := range implicit {
			if x.Class == flow.ImplicitAppendGrowth {
				add(x.Key, x.Function)
			}
		}
	}
	at := s.byPos[posKey(id)]
	if len(at) == 0 {
		return NoDecision
	}
	for _, x := range at[1:] {
		if x.id.Kind != at[0].id.Kind || x.id.Ordinal != at[0].id.Ordinal || origin(x.fn) != origin(at[0].fn) {
			return AmbiguousIdentity
		}
	}
	return ""
}

func posKey(id allocid.ID) allocid.PositionKey {
	return allocid.PositionKey{File: id.File, Line: id.Line, Column: id.Column}
}

// origin names the source function: instantiations of one generic function,
// and the closures inside them, share it.
func origin(fn *ssa.Function) string {
	name := ""
	for p := fn.Parent(); p != nil; fn, p = p, p.Parent() {
		name = fmt.Sprintf("$%d%s", slices.Index(p.AnonFuncs, fn), name)
	}
	if o := fn.Origin(); o != nil {
		fn = o
	}
	return fn.RelString(nil) + name
}
